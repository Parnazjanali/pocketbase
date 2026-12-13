package core

import "github.com/pocketbase/dbx"

// ViewInfo represents a database view's name and SQL definition.
type ViewInfo struct {
	Name string `db:"name"`
	SQL  string `db:"sql"`
}

// Dialect defines database-specific SQL generation and schema inspection methods.
type Dialect interface {
	// Name returns the dialect identifier ("sqlite" or "postgres").
	Name() string

	// TableColumns returns all column names of a single table by its name.
	TableColumns(db dbx.Builder, tableName string) ([]string, error)

	// TableInfo returns detailed column metadata for the specified table.
	TableInfo(db dbx.Builder, tableName string) ([]*TableInfoRow, error)

	// TableIndexes returns a name-grouped map with all non-empty indexes of the specified table.
	TableIndexes(db dbx.Builder, tableName string) (map[string]string, error)

	// HasTable checks if a table or view with the provided name exists (case-insensitive).
	HasTable(db dbx.Builder, tableName string) bool

	// Vacuum executes database optimization/cleanup commands.
	Vacuum(db dbx.Builder) error

	// Optimize executes database statistics/query-planner optimization commands.
	Optimize(db dbx.Builder) error

	// Views returns all user-defined views in the current schema.
	Views(db dbx.Builder) ([]ViewInfo, error)

	// IndexTable returns the table name that owns the given index (case-insensitive),
	// excluding any tables in excludeTables, or "" if not found.
	IndexTable(db dbx.Builder, indexName string, excludeTables ...string) string

	// Checkpoint flushes write-ahead logs to the main database file (no-op for dialects without WAL files).
	Checkpoint(db dbx.Builder) error

	// DefaultTimestampExpr returns the SQL expression for a default UTC timestamp string.
	DefaultTimestampExpr() string

	// DefaultRandomIdExpr returns the SQL expression for generating a default random 15-char ID.
	DefaultRandomIdExpr() string

	// CaseInsensitiveLike returns the operator for case-insensitive pattern matching ("LIKE" vs "ILIKE").
	CaseInsensitiveLike() string

	// JSONContains returns an expression checking if a JSON array column contains the given value parameter.
	JSONContains(column string, valueParam string) dbx.Expression

	// JSONEachTable returns a table-valued expression for iterating over elements of a JSON array parameter.
	JSONEachTable(valueParam string) string

	// ConfigureDB applies dialect-specific connection pool settings.
	ConfigureDB(db *dbx.DB, isConcurrent bool, maxOpenConns int, maxIdleConns int)
}