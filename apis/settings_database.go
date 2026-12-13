package apis

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/hook"
)

const dbMigratingStoreKey = "pb_db_migrating"

var dbMigrateActive atomic.Bool

func dbMigrationGuard() *hook.Handler[*core.RequestEvent] {
	return &hook.Handler[*core.RequestEvent]{
		Id:       "pbDbMigrationGuard",
		Priority: -999,
		Func: func(e *core.RequestEvent) error {
			if dbMigrateActive.Load() {
				if e.Request.Method != http.MethodGet &&
					e.Request.Method != http.MethodHead &&
					e.Request.URL.Path != "/api/settings/database/migrate" {
					return e.JSON(http.StatusServiceUnavailable, map[string]any{
						"status":  http.StatusServiceUnavailable,
						"message": "Database migration is in progress. All write operations are temporarily paused.",
					})
				}
			}
			return e.Next()
		},
	}
}

func settingsDatabaseInfo(e *core.RequestEvent) error {
	dialect := e.App.Dialect().Name()
	location := filepath.Join(e.App.DataDir(), "data.db")

	if rawCfg, err := os.ReadFile(filepath.Join(e.App.DataDir(), "db_config.json")); err == nil {
		var cfg struct {
			DBURL string `json:"dbURL"`
		}
		if json.Unmarshal(rawCfg, &cfg) == nil && cfg.DBURL != "" {
			location = maskDatabaseURL(cfg.DBURL)
		}
	}

	if dialect == "postgres" && !strings.HasPrefix(location, "postgres") {
		location = "PostgreSQL (configured via --db-url)"
	}

	return e.JSON(http.StatusOK, map[string]any{
		"dialect":   dialect,
		"location":  location,
		"migrating": dbMigrateActive.Load(),
	})
}

type databaseMigrateRequest struct {
	TargetType string `json:"targetType"`
	TargetURL  string `json:"targetURL"`
	Confirm    bool   `json:"confirm"`
}

func settingsDatabaseMigrate(e *core.RequestEvent) error {
	form := new(databaseMigrateRequest)
	if err := e.BindBody(form); err != nil {
		return e.BadRequestError("Invalid request body.", err)
	}

	if !form.Confirm {
		return e.BadRequestError("Migration confirmation is required.", nil)
	}

	form.TargetType = strings.ToLower(strings.TrimSpace(form.TargetType))
	form.TargetURL = strings.TrimSpace(form.TargetURL)

	if form.TargetType != "sqlite" && form.TargetType != "postgres" {
		return e.BadRequestError("targetType must be either 'sqlite' or 'postgres'.", nil)
	}

	if form.TargetType == "postgres" {
		if !strings.HasPrefix(form.TargetURL, "postgres://") && !strings.HasPrefix(form.TargetURL, "postgresql://") {
			return e.BadRequestError("targetURL must be a valid postgres:// or postgresql:// connection string.", nil)
		}
		if e.App.Dialect().Name() == "postgres" {
			if rawCfg, err := os.ReadFile(filepath.Join(e.App.DataDir(), "db_config.json")); err == nil {
				var cfg struct {
					DBURL string `json:"dbURL"`
				}
				if json.Unmarshal(rawCfg, &cfg) == nil && cfg.DBURL == form.TargetURL {
					return e.BadRequestError("Target PostgreSQL database is already the active database.", nil)
				}
			}
		}
	} else {
		if form.TargetURL == "" {
			form.TargetURL = filepath.Join(e.App.DataDir(), "data.db")
		}
		if e.App.Dialect().Name() == "sqlite" && form.TargetURL == filepath.Join(e.App.DataDir(), "data.db") {
			return e.BadRequestError("Target SQLite database is already the active database.", nil)
		}
	}

	if !dbMigrateActive.CompareAndSwap(false, true) {
		return e.JSON(http.StatusConflict, map[string]any{
			"status":  http.StatusConflict,
			"message": "A database migration is already in progress.",
		})
	}

	// Pause background cron jobs and mark store flag while migrating
	e.App.Store().Set(dbMigratingStoreKey, true)
	e.App.Cron().Stop()
	defer func() {
		e.App.Store().Set(dbMigratingStoreKey, false)
		dbMigrateActive.Store(false)
		e.App.Cron().Start()
	}()

	// Bootstrap destination DB in an isolated temp data dir so auxiliary.db isn't touched
	tmpDir, err := os.MkdirTemp("", "pb_db_migrate_*")
	if err != nil {
		return e.InternalServerError("Failed to prepare migration workspace.", err)
	}
	defer os.RemoveAll(tmpDir)

	targetApp := core.NewBaseApp(core.BaseAppConfig{
		DataDir: tmpDir,
		DBURL:   form.TargetURL,
	})
	if err := targetApp.Bootstrap(); err != nil {
		return e.BadRequestError("Failed to connect/initialize target database: "+err.Error(), err)
	}
	defer targetApp.ResetBootstrapState()

	// Ensure all custom collections exist in target DB
	collections, err := e.App.FindAllCollections()
	if err != nil {
		return e.InternalServerError("Failed to load collections from source database.", err)
	}
	for _, col := range collections {
		if col.IsView() || targetApp.HasTable(col.Name) {
			continue
		}
		cloned := *col
		cloned.MarkAsNew()
		if err := targetApp.SaveNoValidate(&cloned); err != nil {
			return e.InternalServerError(fmt.Sprintf("Failed to create collection %q in target database.", col.Name), err)
		}
	}

	// Copy all tables from source to target
	tables, err := listDBTables(e.App.DB(), e.App.Dialect())
	if err != nil {
		return e.InternalServerError("Failed to list source tables.", err)
	}

	migratedTables := 0
	migratedRows := 0
	for _, table := range tables {
		if table == core.DefaultMigrationsTable {
			continue
		}
		if !targetApp.Dialect().HasTable(targetApp.DB(), table) {
			continue
		}

		// Clear any seed rows created by Bootstrap() before copying
		if _, err := targetApp.DB().Delete(table, nil).Execute(); err != nil {
			return e.InternalServerError(fmt.Sprintf("Failed to prepare target table %q.", table), err)
		}

		copied, err := copyTableRows(e.App.DB(), e.App.Dialect(), targetApp, table, 500)
		if err != nil {
			return e.InternalServerError(fmt.Sprintf("Failed to migrate data for table %q: %s", table, err.Error()), err)
		}
		migratedTables++
		migratedRows += copied
	}

	// Persist active DB config for next startup
	persistedURL := form.TargetURL
	if form.TargetType == "sqlite" && form.TargetURL == filepath.Join(e.App.DataDir(), "data.db") {
		persistedURL = ""
	}
	cfgBytes, err := json.Marshal(map[string]string{"dbURL": persistedURL})
	if err != nil {
		return e.InternalServerError("Failed to serialize database configuration.", err)
	}
	if err := os.WriteFile(filepath.Join(e.App.DataDir(), "db_config.json"), cfgBytes, 0600); err != nil {
		return e.InternalServerError("Failed to save database configuration.", err)
	}

	return e.JSON(http.StatusOK, map[string]any{
		"status":          "ok",
		"targetType":      form.TargetType,
		"migratedTables":  migratedTables,
		"migratedRows":    migratedRows,
		"restartRequired": true,
	})
}

func maskDatabaseURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.User != nil {
		u.User = url.UserPassword(u.User.Username(), "******")
	}
	return u.String()
}

func listDBTables(db dbx.Builder, dialect core.Dialect) ([]string, error) {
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

func copyTableRows(srcDB dbx.Builder, srcDialect core.Dialect, dstApp core.App, table string, batchSize int) (int, error) {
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

		err = dstApp.RunInTransaction(func(txApp core.App) error {
			for _, row := range rows {
				data := make(dbx.Params, len(cols))
				for _, col := range cols {
					if v, ok := row[col]; ok && v.Valid {
						data[col] = v.String
					} else {
						data[col] = nil
					}
				}
				if _, err := txApp.DB().Insert(table, data).Execute(); err != nil {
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
