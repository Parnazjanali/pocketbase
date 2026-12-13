package core

import (
	"fmt"

	"github.com/pocketbase/dbx"
)

type PostgresDialect struct{}

func (d *PostgresDialect) Name() string {
	return "postgres"
}

func (d *PostgresDialect) TableColumns(db dbx.Builder, tableName string) ([]string, error) {
	columns := []string{}

	err := db.NewQuery(`
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND LOWER(table_name) = LOWER({:tableName})
		ORDER BY ordinal_position
	`).Bind(dbx.Params{"tableName": tableName}).Column(&columns)

	return columns, err
}

func (d *PostgresDialect) TableInfo(db dbx.Builder, tableName string) ([]*TableInfoRow, error) {
	info := []*TableInfoRow{}

	err := db.NewQuery(`
		SELECT
			a.attnum AS cid,
			a.attname AS name,
			pg_catalog.format_type(a.atttypid, a.atttypmod) AS type,
			a.attnotnull AS notnull,
			pg_get_expr(ad.adbin, ad.adrelid) AS dflt_value,
			CASE WHEN i.indisprimary THEN 1 ELSE 0 END AS pk
		FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_class c ON a.attrelid = c.oid
		JOIN pg_catalog.pg_namespace n ON c.relnamespace = n.oid
		LEFT JOIN pg_catalog.pg_attrdef ad ON a.attrelid = ad.adrelid AND a.attnum = ad.adnum
		LEFT JOIN pg_catalog.pg_index i ON c.oid = i.indrelid AND a.attnum = ANY(i.indkey) AND i.indisprimary
		WHERE n.nspname = current_schema()
			AND LOWER(c.relname) = LOWER({:tableName})
			AND a.attnum > 0
			AND NOT a.attisdropped
		ORDER BY a.attnum
	`).Bind(dbx.Params{"tableName": tableName}).All(&info)
	if err != nil {
		return nil, err
	}

	if len(info) == 0 {
		return nil, fmt.Errorf("empty table info probably due to invalid or missing table %s", tableName)
	}

	return info, nil
}

func (d *PostgresDialect) TableIndexes(db dbx.Builder, tableName string) (map[string]string, error) {
	indexes := []struct {
		Name string `db:"indexname"`
		Sql  string `db:"indexdef"`
	}{}

	err := db.NewQuery(`
		SELECT indexname, indexdef
		FROM pg_indexes
		WHERE schemaname = current_schema()
			AND LOWER(tablename) = LOWER({:tableName})
			AND indexname NOT LIKE '%_pkey'
	`).Bind(dbx.Params{"tableName": tableName}).All(&indexes)
	if err != nil {
		return nil, err
	}

	result := make(map[string]string, len(indexes))
	for _, idx := range indexes {
		result[idx.Name] = idx.Sql
	}

	return result, nil
}

func (d *PostgresDialect) HasTable(db dbx.Builder, tableName string) bool {
	var exists int

	err := db.NewQuery(`
		SELECT 1
		FROM information_schema.tables
		WHERE table_schema = current_schema()
			AND LOWER(table_name) = LOWER({:tableName})
		LIMIT 1
	`).Bind(dbx.Params{"tableName": tableName}).Row(&exists)

	return err == nil && exists > 0
}

func (d *PostgresDialect) Vacuum(db dbx.Builder) error {
	_, err := db.NewQuery("VACUUM ANALYZE").Execute()
	return err
}

func (d *PostgresDialect) Optimize(db dbx.Builder) error {
	_, err := db.NewQuery("ANALYZE").Execute()
	return err
}

func (d *PostgresDialect) Views(db dbx.Builder) ([]ViewInfo, error) {
	views := []ViewInfo{}
	err := db.NewQuery(`
		SELECT viewname AS name, 'CREATE VIEW ' || quote_ident(viewname) || ' AS ' || definition AS sql
		FROM pg_views
		WHERE schemaname = current_schema()
	`).All(&views)
	return views, err
}

func (d *PostgresDialect) IndexTable(db dbx.Builder, indexName string, excludeTables ...string) string {
	var tblName string
	q := db.Select("tablename").
		From("pg_indexes").
		AndWhere(dbx.NewExp("schemaname = current_schema()")).
		AndWhere(dbx.NewExp("LOWER(indexname)=LOWER({:indexName})", dbx.Params{"indexName": indexName}))

	for i, tbl := range excludeTables {
		param := fmt.Sprintf("excl%d", i)
		q.AndWhere(dbx.NewExp(fmt.Sprintf("LOWER(tablename)!=LOWER({:%s})", param), dbx.Params{param: tbl}))
	}

	_ = q.Limit(1).Row(&tblName)
	return tblName
}

func (d *PostgresDialect) Checkpoint(db dbx.Builder) error {
	return nil
}

func (d *PostgresDialect) DefaultTimestampExpr() string {
	return "(to_char(now() AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS.MS\"Z\"'))"
}

func (d *PostgresDialect) DefaultRandomIdExpr() string {
	return "('r'||substr(md5(random()::text), 1, 14))"
}

func (d *PostgresDialect) CaseInsensitiveLike() string {
	return "ILIKE"
}

func (d *PostgresDialect) JSONContains(column string, valueParam string) dbx.Expression {
	return dbx.NewExp(fmt.Sprintf(
		"[[%s]]::jsonb @> jsonb_build_array({:%s}::text)",
		column,
		valueParam,
	))
}

func (d *PostgresDialect) JSONEachTable(valueParam string) string {
	return fmt.Sprintf("jsonb_array_elements_text({:%s}::jsonb)", valueParam)
}

func (d *PostgresDialect) ConfigureDB(db *dbx.DB, isConcurrent bool, maxOpenConns int, maxIdleConns int) {
	// Postgres supports row-level locking, so both concurrent and nonconcurrent pools can scale.
	if maxOpenConns > 0 {
		db.DB().SetMaxOpenConns(maxOpenConns)
	} else {
		db.DB().SetMaxOpenConns(25)
	}
	if maxIdleConns > 0 {
		db.DB().SetMaxIdleConns(maxIdleConns)
	} else {
		db.DB().SetMaxIdleConns(10)
	}
}