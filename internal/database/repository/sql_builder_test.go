package repository

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestNewSQLBuilder_Success(t *testing.T) {
	t.Parallel()
	t.Run("success", func(t *testing.T) {
		builder := NewSQLBuilder[A]()
		if builder == nil {
			t.Errorf("expected builder to not be nil")
		}
	})
}

func TestNewSQLBuilder_Fail(t *testing.T) {
	t.Parallel()
	testCases := []struct {
		desc   string
		fn     func()
		errMsg string
	}{
		{
			desc:   "no info field",
			errMsg: "first field must be info field",
			fn: func() {
				type a struct {
					Name string
				}
				_ = NewSQLBuilder[a]()
			},
		},
		{
			desc:   "no info tag",
			errMsg: "db info value not set",
			fn: func() {
				type a struct {
					_    struct{}
					Name string
				}
				_ = NewSQLBuilder[a]()
			},
		},
		{
			desc:   "src not set at struct field",
			errMsg: "src not set at struct field name name of a",
			fn: func() {
				type a struct {
					_    struct{} `db:"a"`
					Name string   `db:"name" table:"public.b"`
				}
				_ = NewSQLBuilder[a]()
			},
		},
		{
			desc:   "dest not set at struct field",
			errMsg: "dest not set at struct field name name of a",
			fn: func() {
				type a struct {
					_    struct{} `db:"a"`
					Name string   `db:"name" table:"public.b" src:"id"`
				}
				_ = NewSQLBuilder[a]()
			},
		},
		{
			desc:   "through_dest not set at struct field",
			errMsg: "through_dest not set at struct field name name of a",
			fn: func() {
				type a struct {
					_    struct{} `db:"a"`
					Name string   `db:"name" table:"public.b" src:"id" dest:"id" through:"public.ab"`
				}
				_ = NewSQLBuilder[a]()
			},
		},
		{
			desc:   "through_src not set at struct field",
			errMsg: "through_src not set at struct field name name of a",
			fn: func() {
				type a struct {
					_    struct{} `db:"a"`
					Name string   `db:"name" table:"public.b" src:"id" dest:"id" through:"public.ab" through_dest:"id"`
				}
				_ = NewSQLBuilder[a]()
			},
		},
	}
	for _, tC := range testCases {
		t.Run(tC.desc, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("expected panic")
				} else {
					errMsg := fmt.Sprintf("%s", r)
					if errMsg != tC.errMsg {
						t.Errorf("expected error message to be '%s', got %s", tC.errMsg, errMsg)
					}
				}
			}()
			tC.fn()
		})
	}
}

type A struct {
	_   struct{} `db:"a" json:"-"`
	ID  string   `db:"id,pk" json:"id"`
	Age int64    `db:"age" json:"age"`
	B   *B       `db:"b" src:"id" dest:"a_id" table:"public.b" json:"b,omitempty"`
	Cs  []*C     `db:"cs" src:"id" dest:"a_id" table:"public.c" json:"cs,omitempty"`
	Ds  []*D     `db:"ds" src:"id" dest:"id" table:"public.d" through:"public.ad" through_src:"a_id" through_dest:"d_id" json:"ds,omitempty"`
}
type B struct {
	_    struct{} `db:"b" json:"-"`
	ID   string   `db:"id" json:"id"`
	Body string   `db:"body" json:"body"`
	AID  string   `db:"a_id" json:"a_id"`
	A    *A       `db:"a" src:"a_id" dest:"id" table:"public.a" json:"a,omitempty"`
}
type C struct {
	_    struct{} `db:"c" json:"-"`
	ID   string   `db:"id" json:"id"`
	Code int64    `db:"code" json:"code"`
	AID  string   `db:"a_id" json:"a_id"`
	A    *A       `db:"a" src:"a_id" dest:"id" table:"public.a" json:"a,omitempty"`
}
type D struct {
	_    struct{}  `db:"d" json:"-"`
	ID   string    `db:"id" json:"id"`
	Date time.Time `db:"date" json:"date"`
	As   []*A      `db:"as" src:"id" dest:"id" table:"public.a" through:"public.ad" through_src:"d_id" through_dest:"a_id" json:"as,omitempty"`
}
type AD struct {
	_   struct{} `db:"ad" json:"-"`
	AID string   `db:"a_id" json:"a_id"`
	DID string   `db:"d_id" json:"d_id"`
}

var (
	ABuilder = NewSQLBuilder[A](
		UuidV7Generator,
	)
	BBuilder = NewSQLBuilder[B](
		UuidV7Generator,
	)
	CBuilder = NewSQLBuilder[C](
		UuidV7Generator,
	)
	DBuilder = NewSQLBuilder[D](
		UuidV7Generator,
	)
	ADBuilder = NewSQLBuilder[AD](
		InsertID,
	)
)

type builderWhereTest[T any] struct {
	name string // description of this test case
	// Named input parameters for target function.
	builder *SQLBuilder[T]
	where   *map[string]any
	args    *[]any
	want    string
	wantErr bool
}

func TestSQLBuilder_Models_WhereError(t *testing.T) {
	tests := []builderWhereTest[A]{
		{
			name:    "a: where id_eq_hello",
			builder: ABuilder,
			where: &map[string]any{
				"id": map[string]any{
					"_eq": "hello",
				},
			},
			args:    &[]any{},
			wantErr: false,
			want:    "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.id = $1",
		},
		{
			name:    "a: where age_eq_10",
			builder: ABuilder,
			where: &map[string]any{
				"age": map[string]any{
					"_eq": 10,
				},
			},
			args:    &[]any{},
			wantErr: false,
			want:    "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.age = $1",
		},
		{
			name:    "a: where id_eq_hello, age_eq_10",
			builder: ABuilder,
			where: &map[string]any{
				"id": map[string]any{
					"_eq": "hello",
				},
				"age": map[string]any{
					"_eq": 10,
				},
			},
			args:    &[]any{},
			wantErr: false,
			want:    "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.id = $1 AND public.a.age = $2",
		},
		{
			name:    "a: where id_eq_hello or age_eq_10",
			builder: ABuilder,
			where: &map[string]any{
				"_or": []map[string]any{
					{
						"id": map[string]any{
							"_eq": "hello",
						},
					},
					{
						"age": map[string]any{
							"_eq": 10,
						},
					},
				},
			},
			args:    &[]any{},
			wantErr: false,
			want:    "SELECT public.a.id,public.a.age FROM public.a WHERE (public.a.id = $1 OR public.a.age = $2)",
		},
		{
			name:    "a: where id _eq hello and age _eq 10",
			builder: ABuilder,
			where: &map[string]any{
				"_and": []map[string]any{
					{
						"id": map[string]any{
							"_eq": "hello",
						},
					},
					{
						"age": map[string]any{
							"_eq": 10,
						},
					},
				},
			},
			args:    &[]any{},
			wantErr: false,
			want:    "SELECT public.a.id,public.a.age FROM public.a WHERE (public.a.id = $1 AND public.a.age = $2)",
		},
		{
			name:    "a: field and _or",
			builder: ABuilder,
			where: &map[string]any{
				"id":  map[string]any{"_eq": "x"},
				"_or": []map[string]any{{"id": map[string]any{"_eq": "a"}}, {"age": map[string]any{"_eq": 1}}},
			},
			args: &[]any{},
			want: "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.id = $1 AND (public.a.id = $2 OR public.a.age = $3)",
		},
		{
			name:    "a: field and _and",
			builder: ABuilder,
			where: &map[string]any{
				"id":   map[string]any{"_eq": "x"},
				"_and": []map[string]any{{"age": map[string]any{"_gt": 1}}, {"age": map[string]any{"_lt": 9}}},
			},
			args: &[]any{},
			want: "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.id = $1 AND (public.a.age > $2 AND public.a.age < $3)",
		},
		{
			name:    "a: field and _not",
			builder: ABuilder,
			where: &map[string]any{
				"id":   map[string]any{"_eq": "x"},
				"_not": map[string]any{"age": map[string]any{"_eq": 1}},
			},
			args: &[]any{},
			want: "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.id = $1 AND NOT (public.a.age = $2)",
		},
		{
			name:    "a: _and, _or and _not together",
			builder: ABuilder,
			where: &map[string]any{
				"_not": map[string]any{"id": map[string]any{"_eq": "x"}},
				"_or":  []map[string]any{{"id": map[string]any{"_eq": "a"}}, {"id": map[string]any{"_eq": "b"}}},
				"_and": []map[string]any{{"age": map[string]any{"_gt": 1}}},
			},
			args: &[]any{},
			want: "SELECT public.a.id,public.a.age FROM public.a WHERE (public.a.age > $1) AND (public.a.id = $2 OR public.a.id = $3) AND NOT (public.a.id = $4)",
		},
		{
			name:    "a: several operators on one field",
			builder: ABuilder,
			where: &map[string]any{
				"age": map[string]any{"_lt": 9, "_gt": 1},
			},
			args: &[]any{},
			want: "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.age > $1 AND public.a.age < $2",
		},
		{
			name:    "a: several fields of one relation",
			builder: ABuilder,
			where: &map[string]any{
				"cs": map[string]any{"id": map[string]any{"_eq": "c"}, "a_id": map[string]any{"_eq": "a"}},
			},
			args: &[]any{},
			want: "SELECT public.a.id,public.a.age FROM public.a WHERE public.a.id IN (SELECT public.c.a_id FROM public.c WHERE public.c.id = $1 AND public.c.a_id = $2)",
		},
		{
			name:    "a: error: unknown operator",
			builder: ABuilder,
			where:   &map[string]any{"id": map[string]any{"eq": "x"}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: plain value",
			builder: ABuilder,
			where:   &map[string]any{"id": "x"},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: no operator",
			builder: ABuilder,
			where:   &map[string]any{"id": map[string]any{}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: empty relation",
			builder: ABuilder,
			where:   &map[string]any{"cs": map[string]any{}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: _or with the wrong type",
			builder: ABuilder,
			where:   &map[string]any{"_or": "x"},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: _and with the wrong type",
			builder: ABuilder,
			where:   &map[string]any{"_and": "x"},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: _not with the wrong type",
			builder: ABuilder,
			where:   &map[string]any{"_not": "x"},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: empty _or",
			builder: ABuilder,
			where:   &map[string]any{"_or": []map[string]any{}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: empty _and",
			builder: ABuilder,
			where:   &map[string]any{"_and": []map[string]any{}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: empty _not",
			builder: ABuilder,
			where:   &map[string]any{"_not": map[string]any{}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: _or with an empty filter",
			builder: ABuilder,
			where:   &map[string]any{"_or": []map[string]any{{}}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: nil value next to a good filter",
			builder: ABuilder,
			where:   &map[string]any{"id": map[string]any{"_eq": "x"}, "age": map[string]any{"_eq": nil}},
			args:    &[]any{},
			wantErr: true,
		},
		{
			name:    "a: error: bad filter next to a good one",
			builder: ABuilder,
			where:   &map[string]any{"id": map[string]any{"_eq": "x"}, "age": map[string]any{"eq": 1}},
			args:    &[]any{},
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testWhere(t, tt)
		})
	}
}

func testWhere[A any](t *testing.T, tt builderWhereTest[A]) {
	query := fmt.Sprintf("SELECT %s FROM %s", tt.builder.QualifiedColumnNamesJoined(), tt.builder.TableName())
	got, gotErr := tt.builder.WhereError(context.Background(), tt.where, tt.args)
	query += fmt.Sprintf(" WHERE %s", got)
	if tt.wantErr {
		if gotErr == nil {
			t.Fatalf("WhereError() = %q, want an error", got)
		}
		return
	}
	if gotErr != nil {
		t.Fatalf("WhereError() failed: %v", gotErr)
	}
	if query != tt.want {
		t.Errorf("WhereError() = %v, want %v", query, tt.want)
	}
}

// A broken filter is only visible after a deploy if it is logged.
func TestWhereError_ReturnsBrokenFilters(t *testing.T) {
	logs := captureLogs(t)
	_, err := ABuilder.WhereError(t.Context(), &map[string]any{"id": map[string]any{"eq": "secret value"}}, &[]any{})
	if err == nil {
		t.Fatal("WhereError() succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "unknown operator eq on id") {
		t.Errorf("error = %q, want it to name the operator and field", err)
	} else if strings.Contains(err.Error(), "secret value") {
		t.Errorf("error = %q, want no filter values", err)
	}
	if logs.Len() != 0 {
		t.Errorf("log = %q, want nothing: the caller logs the error", logs)
	}
}

func TestDelete_ReturnsMissingFilter(t *testing.T) {
	logs := captureLogs(t)
	_, err := User.Delete(t.Context(), nil, nil)
	if err == nil {
		t.Fatal("Delete() succeeded, want an error")
	}
	if !strings.Contains(err.Error(), "a filter is required") {
		t.Errorf("error = %q, want the refusal", err)
	}
	if logs.Len() != 0 {
		t.Errorf("log = %q, want nothing: the caller logs the error", logs)
	}
}

func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}
