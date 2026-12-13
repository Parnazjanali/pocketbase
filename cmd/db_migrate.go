package cmd

import (
	"fmt"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/spf13/cobra"
)

// NewDBMigrateCommand creates and returns a new command for migrating data
// between SQLite and Postgres databases.
func NewDBMigrateCommand(app core.App) *cobra.Command {
	var fromDSN string
	var toDSN string
	var batchSize int

	command := &cobra.Command{
		Use:          "db-migrate",
		Short:        "Migrate data between SQLite and Postgres databases",
		SilenceUsage: true,
		RunE: func(command *cobra.Command, args []string) error {
			if fromDSN == "" || toDSN == "" {
				return fmt.Errorf("both --from and --to flags are required")
			}
			if fromDSN == toDSN {
				return fmt.Errorf("--from and --to must be different")
			}

			srcDB, srcDialect, err := openMigrationDB(fromDSN)
			if err != nil {
				return fmt.Errorf("failed to open source database: %w", err)
			}
			defer srcDB.Close()

			dstDB, dstDialect, err := openMigrationDB(toDSN)
			if err != nil {
				return fmt.Errorf("failed to open destination database: %w", err)
			}
			defer dstDB.Close()

			tables, err := listTables(srcDB, srcDialect)
			if err != nil {
				return fmt.Errorf("failed to list source tables: %w", err)
			}

			for _, table := range tables {
				if !dstDialect.HasTable(dstDB, table) {
					fmt.Printf("Skipping table %q (not present in destination)\n", table)
					continue
				}

				count, err := copyTableData(srcDB, srcDialect, dstDB, table, batchSize)
				if err != nil {
					return fmt.Errorf("failed to migrate table %q: %w", table, err)
				}
				fmt.Printf("Migrated %d rows in table %q\n", count, table)
			}

			fmt.Println("Database migration completed successfully.")
			return nil
		},
	}

	command.Flags().StringVar(&fromDSN, "from", "", "source database path or connection URL (e.g. ./pb_data/data.db or postgres://...)")
	command.Flags().StringVar(&toDSN, "to", "", "destination database path or connection URL (e.g. postgres://... or ./pb_data/data.db)")
	command.Flags().IntVar(&batchSize, "batch-size", 500, "number of rows to copy per batch")

	return command
}

func openMigrationDB(dsn string) (*dbx.DB, core.Dialect, error) {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		db, err := dbx.Open("pgx", dsn)
		if err != nil {
			return nil, nil, err
		}
		return db, &core.PostgresDialect{}, nil
	}

	db, err := core.DefaultDBConnect(dsn)
	if err != nil {
		return nil, nil, err
	}
	return db, &core.SqliteDialect{}, nil
}

func listTables(db *dbx.DB, dialect core.Dialect) ([]string, error) {
	var tables []string
	if dialect.Name() == "postgres" {
		err := db.NewQuery(`
			SELECT table_name
			FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'
			ORDER BY table_name
		`).Column(&tables)
		return tables, err
	}

	err := db.NewQuery(`
		SELECT name
		FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%'
		ORDER BY name
	`).Column(&tables)
	return tables, err
}

func copyTableData(srcDB *dbx.DB, srcDialect core.Dialect, dstDB *dbx.DB, table string, batchSize int) (int, error) {
	cols, err := srcDialect.TableColumns(srcDB, table)
	if err != nil || len(cols) == 0 {
		return 0, err
	}

	total := 0
	offset := 0
	for {
		rows := []dbx.NullStringMap{}
		err := srcDB.Select(cols...).
			From(table).
			Limit(int64(batchSize)).
			Offset(int64(offset)).
			All(&rows)
		if err != nil {
			return total, err
		}
		if len(rows) == 0 {
			break
		}

		err = dstDB.Transactional(func(tx *dbx.Tx) error {
			for _, row := range rows {
				data := make(dbx.Params, len(cols))
				for _, col := range cols {
					if v, ok := row[col]; ok && v.Valid {
						data[col] = v.String
					} else {
						data[col] = nil
					}
				}
				if _, err := tx.Insert(table, data).Execute(); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}

		total += len(rows)
		offset += len(rows)
		if len(rows) < batchSize {
			break
		}
	}

	return total, nil
}
