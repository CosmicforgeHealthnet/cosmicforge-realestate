package core

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Base is embedded by every workspace-owned entity.
type Base struct {
	ID          ids.ID    `json:"id"`
	WorkspaceID ids.ID    `json:"workspace_id"`
	State       string    `json:"state"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// New returns a Base in the principal's workspace.
func (c *C) New(state string) Base {
	return Base{ID: ids.New(), WorkspaceID: c.P.Workspace, State: state, Version: 1}
}

// Set is a column assignment list.
type Set map[string]any

var columnCache sync.Map

type column struct {
	name  string
	index []int
}

func columnsOf(t reflect.Type) []column {
	if v, ok := columnCache.Load(t); ok {
		return v.([]column)
	}
	var out []column
	var walk func(t reflect.Type, at []int)
	walk = func(t reflect.Type, at []int) {
		for i := range t.NumField() {
			f := t.Field(i)
			idx := append(slices.Clone(at), i)
			if f.Anonymous {
				walk(f.Type, idx)
				continue
			}
			name := f.Tag.Get("db")
			if name == "" {
				name, _, _ = strings.Cut(f.Tag.Get("json"), ",")
			}
			if f.IsExported() && name != "" && name != "-" {
				out = append(out, column{name, idx})
			}
		}
	}
	walk(t, nil)
	columnCache.Store(t, out)
	return out
}

// Columns is the select list of T, from its struct tags.
func Columns[T any]() string {
	cols := columnsOf(typeOf[T]())
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.name
	}
	return strings.Join(names, ",")
}

func scanRow[T any](row pgx.CollectableRow) (T, error) {
	var v T
	rv := reflect.ValueOf(&v).Elem()
	cols := columnsOf(rv.Type())
	dst := make([]any, len(cols))
	for i, c := range cols {
		dst[i] = rv.FieldByIndex(c.index).Addr().Interface()
	}
	return v, row.Scan(dst...)
}

// One reads a single row of T: SELECT <columns> FROM <rest>.
func One[T any](c *C, notFound, rest string, args ...any) (T, error) {
	var zero T
	rows, err := c.DB().Query(c, "SELECT "+Columns[T]()+" FROM "+rest, args...)
	if err != nil {
		return zero, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanRow[T])
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, Missing(notFound)
	}
	return v, err
}

// Missing is the not-found answer for a kind of record. It is also the
// answer for a record of another workspace, so nothing leaks its existence.
func Missing(kind string) error {
	return apperrors.NotFound(strings.ToUpper(strings.ReplaceAll(kind, " ", "_"))+"_NOT_FOUND", "The "+kind+" was not found.")
}

// Own reads a row of the caller's workspace.
func Own[T any](c *C, table, kind string, id ids.ID) (T, error) {
	return One[T](c, kind, table+" WHERE id=$1 AND workspace_id=$2", id, c.P.Workspace)
}

// Lock is Own with a row lock for the rest of the transaction.
func Lock[T any](c *C, table, kind string, id ids.ID) (T, error) {
	return One[T](c, kind, table+" WHERE id=$1 AND workspace_id=$2 FOR UPDATE", id, c.P.Workspace)
}

// All reads every matching row (bounded result sets only).
func All[T any](c *C, rest string, args ...any) ([]T, error) {
	rows, err := c.DB().Query(c, "SELECT "+Columns[T]()+" FROM "+rest, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, scanRow[T])
	if out == nil {
		out = []T{}
	}
	return out, err
}

// Page is a keyset page, newest first.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// Paging documents the shared list parameters.
func Paging() Option {
	return func(r *Route) {
		r.Query = append(r.Query, Param{Name: "limit", Description: "Page size, 1-100 (default 50)."}, Param{Name: "cursor", Description: "next_cursor of the previous page."})
	}
}

// List pages T by descending id (UUIDv7, so by creation time). where is a
// constant condition using $1.. for args.
func List[T any](c *C, table, where string, args ...any) (Page[T], error) {
	limit := 50
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 100 {
			return Page[T]{}, apperrors.InvalidRequest("limit must be 1-100.")
		}
		limit = n
	}
	if s := c.Query("cursor"); s != "" {
		id, err := ids.ParseV7(s)
		if err != nil {
			return Page[T]{}, apperrors.InvalidRequest("Unknown cursor.")
		}
		args = append(args, id)
		where = fmt.Sprintf("(%s) AND id<$%d", where, len(args))
	}
	args = append(args, limit+1)
	items, err := All[T](c, fmt.Sprintf("%s WHERE %s ORDER BY id DESC LIMIT $%d", table, where, len(args)), args...)
	if err != nil {
		return Page[T]{}, err
	}
	p := Page[T]{Items: items}
	if len(items) > limit {
		p.Items = items[:limit]
		last := reflect.ValueOf(p.Items[limit-1]).FieldByName("ID").Interface().(ids.ID).String()
		p.NextCursor = &last
	}
	return p, nil
}

// Insert writes v (created_at, updated_at and version take their defaults)
// and returns the stored row.
func Insert[T any](c *C, table string, v T) (T, error) {
	var names, marks []string
	var args []any
	rv := reflect.ValueOf(v)
	for _, col := range columnsOf(rv.Type()) {
		if col.name == "created_at" || col.name == "updated_at" || col.name == "version" {
			continue
		}
		f := rv.FieldByIndex(col.index)
		if f.Kind() == reflect.Slice && f.IsNil() {
			f = reflect.MakeSlice(f.Type(), 0, 0)
		} else if f.Kind() == reflect.Map && f.IsNil() {
			f = reflect.MakeMap(f.Type())
		}
		args = append(args, f.Interface())
		names, marks = append(names, col.name), append(marks, "$"+strconv.Itoa(len(args)))
	}
	rows, err := c.DB().Query(c, "INSERT INTO "+table+"("+strings.Join(names, ",")+") VALUES("+strings.Join(marks, ",")+") RETURNING "+Columns[T](), args...)
	if err != nil {
		return v, err
	}
	return pgx.CollectExactlyOneRow(rows, scanRow[T])
}

// ErrStale is returned when the caller's version is not current.
var ErrStale = apperrors.Conflict("STALE_VERSION", "This record changed since you read it. Reload and try again.")

// Update changes columns of a row whose version is still version.
func Update[T any](c *C, table string, id ids.ID, version int64, set Set) (T, error) {
	names := slices.Sorted(maps.Keys(set))
	args := []any{id, version}
	parts := []string{"version=version+1", "updated_at=now()"}
	for _, n := range names {
		args = append(args, set[n])
		parts = append(parts, n+"=$"+strconv.Itoa(len(args)))
	}
	var zero T
	rows, err := c.DB().Query(c, "UPDATE "+table+" SET "+strings.Join(parts, ",")+" WHERE id=$1 AND version=$2 RETURNING "+Columns[T](), args...)
	if err != nil {
		return zero, err
	}
	v, err := pgx.CollectExactlyOneRow(rows, scanRow[T])
	if errors.Is(err, pgx.ErrNoRows) {
		return zero, ErrStale
	}
	return v, err
}

// Exec runs a statement and returns the affected rows.
func (c *C) Exec(sql string, args ...any) (int64, error) {
	tag, err := c.DB().Exec(c, sql, args...)
	return tag.RowsAffected(), err
}

// Scan reads one row into dst; found is false when there is none.
func (c *C) Scan(dst []any, sql string, args ...any) (bool, error) {
	err := c.DB().QueryRow(c, sql, args...).Scan(dst...)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// Exists evaluates SELECT EXISTS(SELECT 1 FROM <rest>).
func (c *C) Exists(rest string, args ...any) (bool, error) {
	var ok bool
	err := c.DB().QueryRow(c, "SELECT EXISTS(SELECT 1 FROM "+rest+")", args...).Scan(&ok)
	return ok, err
}

// Code is the machine-readable code of a refusal, or empty for a failure.
func Code(err error) string {
	var app *apperrors.Error
	if errors.As(err, &app) && app.Status < 500 {
		return app.Code
	}
	return ""
}

// dbError maps constraint violations to client errors; the database is the
// last guard, not the first message.
func dbError(err error) error {
	var pg *pgconn.PgError
	if err == nil || !errors.As(err, &pg) {
		return err
	}
	var app *apperrors.Error
	if errors.As(err, &app) {
		return err
	}
	switch pg.Code {
	case "23505":
		return apperrors.Conflict("DUPLICATE", "An equivalent record already exists.").WithCause(err)
	case "23P01":
		return apperrors.Conflict("SLOT_UNAVAILABLE", "That time overlaps a confirmed reservation.").WithCause(err)
	case "23514", "23502", "22P02":
		return apperrors.Unprocessable("INVALID_RECORD", "The record breaks a rule of this workflow.").WithCause(err)
	case "23503":
		return apperrors.Unprocessable("UNKNOWN_REFERENCE", "A referenced record does not exist.").WithCause(err)
	case "40001", "40P01":
		return apperrors.Conflict("CONCURRENT_CHANGE", "Another change happened at the same time. Try again.").WithCause(err)
	}
	return err
}
