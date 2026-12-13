package core

import (
	"os"
	"testing"

	"github.com/pocketbase/dbx"
)

func TestDialectBasics(t *testing.T) {
	sqlite := &SqliteDialect{}
	if sqlite.Name() != "sqlite" {
		t.Fatalf("expected sqlite, got %q", sqlite.Name())
	}
	if sqlite.CaseInsensitiveLike() != "LIKE" {
		t.Fatalf("expected LIKE, got %q", sqlite.CaseInsensitiveLike())
	}

	pg := &PostgresDialect{}
	if pg.Name() != "postgres" {
		t.Fatalf("expected postgres, got %q", pg.Name())
	}
	if pg.CaseInsensitiveLike() != "ILIKE" {
		t.Fatalf("expected ILIKE, got %q", pg.CaseInsensitiveLike())
	}
}

func TestDialectJSONContains(t *testing.T) {
	sqlite := &SqliteDialect{}
	sqliteSQL := sqlite.JSONContains("products", "p1").Build(nil, dbx.Params{})
	expectedSqlite := "EXISTS (SELECT 1 FROM json_each([[products]]) WHERE value = {:p1})"
	if sqliteSQL != expectedSqlite {
		t.Fatalf("expected %q, got %q", expectedSqlite, sqliteSQL)
	}

	pg := &PostgresDialect{}
	pgSQL := pg.JSONContains("products", "p1").Build(nil, dbx.Params{})
	expectedPG := "[[products]]::jsonb @> jsonb_build_array({:p1}::text)"
	if pgSQL != expectedPG {
		t.Fatalf("expected %q, got %q", expectedPG, pgSQL)
	}
}

func TestPostgresDialectIntegration(t *testing.T) {
	dsn := os.Getenv("PB_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("PB_TEST_POSTGRES_DSN is not set")
	}

	db, err := DefaultDBConnect(dsn)
	if err != nil {
		t.Fatalf("failed to connect to postgres: %v", err)
	}
	defer db.Close()

	d := &PostgresDialect{}
	d.ConfigureDB(db, false, 0, 0)

	_, err = db.NewQuery(`DROP TABLE IF EXISTS test_invoices`).Execute()
	if err != nil {
		t.Fatalf("failed to drop table: %v", err)
	}

	_, err = db.NewQuery(`CREATE TABLE test_invoices (id TEXT PRIMARY KEY, products JSONB NOT NULL)`).Execute()
	if err != nil {
		t.Fatalf("failed to create table: %v", err)
	}
	defer db.NewQuery(`DROP TABLE IF EXISTS test_invoices`).Execute()

	if !d.HasTable(db, "test_invoices") {
		t.Fatalf("expected HasTable(test_invoices) to be true")
	}

	cols, err := d.TableColumns(db, "test_invoices")
	if err != nil || len(cols) != 2 {
		t.Fatalf("expected 2 columns, got %v (err: %v)", cols, err)
	}

	info, err := d.TableInfo(db, "test_invoices")
	if err != nil || len(info) != 2 {
		t.Fatalf("expected 2 TableInfo rows, got %v (err: %v)", info, err)
	}

	_, err = db.NewQuery(`INSERT INTO test_invoices (id, products) VALUES ('inv1', '["p1", "p2"]'::jsonb), ('inv2', '["p3"]'::jsonb)`).Execute()
	if err != nil {
		t.Fatalf("failed to insert rows: %v", err)
	}

	var matched []string
	err = db.Select("id").
		From("test_invoices").
		Where(d.JSONContains("products", "prod")).
		Bind(dbx.Params{"prod": "p2"}).
		Column(&matched)
	if err != nil {
		t.Fatalf("JSONContains query failed: %v", err)
	}
	if len(matched) != 1 || matched[0] != "inv1" {
		t.Fatalf("expected [inv1], got %v", matched)
	}
}
