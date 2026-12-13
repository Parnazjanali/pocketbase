package core

import (
	"fmt"

	"github.com/pocketbase/dbx"
)

type SqliteDialect struct{}

func (d *SqliteDialect) Name() string {
	return "sqlite"
}

func (d *SqliteDialect) TableColumns(db dbx.Builder, tableName string) ([]string, error) {
	columns := []string{}

	err := db.NewQuery("SELECT name FROM PRAGMA_TABLE_INFO({:tableName})").
		Bind(dbx.Params{"tableName": tableName}).
		Column(&columns)

	return columns, err
}

func (d *SqliteDialect) TableInfo(db dbx.Builder, tableName string) ([]*TableInfoRow, error) {
	info := []*TableInfoRow{}

	err := db.NewQuery("SELECT * FROM PRAGMA_TABLE_INFO({:tableName})").
		Bind(dbx.Params{"tableName": tableName}).
		All(&info)
	if err != nil {
		return nil, err
	}

	if len(info) == 0 {
		return nil, fmt.Errorf("empty table info probably due to invalid or missing table %s", tableName)
	}

	return info, nil
}

func (d *SqliteDialect) TableIndexes(db dbx.Builder, tableName string) (map[string]string, error) {
	indexes := []struct {
		Name string
		Sql  string
	}{}

	err := db.Select("name", "sql").
		From("sqlite_master").
		AndWhere(dbx.NewExp("sql is not null")).
		AndWhere(dbx.HashExp{
			"type":     "index",
			"tbl_name": tableName,
		}).
		All(&indexes)
	if err != nil {
		return nil, err
	}

	result := make(map[string]string, len(indexes))
	for _, idx := range indexes {
		result[idx.Name] = idx.Sql
	}

	return result, nil
}

func (d *SqliteDialect) HasTable(db dbx.Builder, tableName string) bool {
	var exists int

	err := db.Select("(1)").
		From("sqlite_schema").
		AndWhere(dbx.HashExp{"type": []any{"table", "view"}}).
		AndWhere(dbx.NewExp("LOWER([[name]])=LOWER({:tableName})", dbx.Params{"tableName": tableName})).
		Limit(1).
		Row(&exists)

	return err == nil && exists > 0
}

func (d *SqliteDialect) Vacuum(db dbx.Builder) error {
	_, err := db.NewQuery("VACUUM").Execute()
	return err
}

func (d *SqliteDialect) Optimize(db dbx.Builder) error {
	_, err := db.NewQuery("PRAGMA optimize").Execute()
	return err
}

func (d *SqliteDialect) Views(db dbx.Builder) ([]ViewInfo, error) {
	views := []ViewInfo{}
	err := db.Select("name", "sql").
		From("sqlite_master").
		AndWhere(dbx.NewExp("sql is not null")).
		AndWhere(dbx.HashExp{"type": "view"}).
		All(&views)
	return views, err
}

func (d *SqliteDialect) IndexTable(db dbx.Builder, indexName string, excludeTables ...string) string {
	var tblName string
	q := db.Select("tbl_name").
		From("sqlite_master").
		AndWhere(dbx.HashExp{"type": "index"}).
		AndWhere(dbx.NewExp("LOWER([[name]])=LOWER({:indexName})", dbx.Params{"indexName": indexName}))

	for i, tbl := range excludeTables {
		param := fmt.Sprintf("excl%d", i)
		q.AndWhere(dbx.NewExp(fmt.Sprintf("LOWER([[tbl_name]])!=LOWER({:%s})", param), dbx.Params{param: tbl}))
	}

	_ = q.Limit(1).Row(&tblName)
	return tblName
}

func (d *SqliteDialect) Checkpoint(db dbx.Builder) error {
	_, err := db.NewQuery("PRAGMA wal_checkpoint(TRUNCATE)").Execute()
	return err
}

func (d *SqliteDialect) DefaultTimestampExpr() string {
	return "(strftime('%Y-%m-%d %H:%M:%fZ'))"
}

func (d *SqliteDialect) DefaultRandomIdExpr() string {
	return "('r'||lower(hex(randomblob(7))))"
}

func (d *SqliteDialect) CaseInsensitiveLike() string {
	return "LIKE"
}

func (d *SqliteDialect) JSONContains(column string, valueParam string) dbx.Expression {
	return dbx.NewExp(fmt.Sprintf(
		"EXISTS (SELECT 1 FROM json_each([[%s]]) WHERE value = {:%s})",
		column,
		valueParam,
	))
}

func (d *SqliteDialect) JSONEachTable(valueParam string) string {
	return fmt.Sprintf("json_each({:%s})", valueParam)
}

func (d *SqliteDialect) ConfigureDB(db *dbx.DB, isConcurrent bool, maxOpenConns int, maxIdleConns int) {
	if isConcurrent {
		db.DB().SetMaxOpenConns(maxOpenConns)
		db.DB().SetMaxIdleConns(maxIdleConns)
	} else {
		// SQLite allows only a single writer at a time.
		db.DB().SetMaxOpenConns(1)
		db.DB().SetMaxIdleConns(1)
	}
}