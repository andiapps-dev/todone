package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/lib/pq"
)

// A database that fails on purpose: the Nth statement (query, exec, begin or commit) a store method sends comes
// back as an error. Running a method with N = 1, 2, 3 ... until nothing fails walks it past every "the database
// said no" branch, which a working database never reaches. What is checked is that the failure is reported (or,
// where the code deliberately carries on, that it does not panic or hang) and that the data is left usable.

var errInjected = errors.New("injected database failure")

type faultState struct {
	failAt  int64 // 1-based; 0 = never
	count   atomic.Int64
	tripped atomic.Bool
}

func (f *faultState) hit() error {
	if f.count.Add(1) == f.failAt {
		f.tripped.Store(true)
		return errInjected
	}
	return nil
}

type faultConnector struct {
	inner driver.Connector
	f     *faultState
}

func (c faultConnector) Connect(ctx context.Context) (driver.Conn, error) {
	cn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &faultConn{Conn: cn, f: c.f}, nil
}
func (c faultConnector) Driver() driver.Driver { return c.inner.Driver() }

type faultConn struct {
	driver.Conn
	f *faultState
}

func (c *faultConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if err := c.f.hit(); err != nil {
		return nil, err
	}
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, args)
}

func (c *faultConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if err := c.f.hit(); err != nil {
		return nil, err
	}
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
}

func (c *faultConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	if err := c.f.hit(); err != nil {
		return nil, err
	}
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, o)
	if err != nil {
		return nil, err
	}
	return &faultTx{Tx: tx, f: c.f}, nil
}

func (c *faultConn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	return c.Conn.(driver.ConnPrepareContext).PrepareContext(ctx, q)
}

func (c *faultConn) CheckNamedValue(nv *driver.NamedValue) error {
	return c.Conn.(driver.NamedValueChecker).CheckNamedValue(nv)
}

type faultTx struct {
	driver.Tx
	f *faultState
}

func (t *faultTx) Commit() error {
	if err := t.f.hit(); err != nil {
		_ = t.Tx.Rollback()
		return err
	}
	return t.Tx.Commit()
}

// faulty returns a copy of the store whose every statement goes through the fault counter.
func faulty(t *testing.T, s *Store) (*Store, *faultState) {
	t.Helper()
	cp, f := faultyStore(t, s)
	t.Cleanup(func() { cp.db.Close() })
	return cp, f
}

func faultyStore(t *testing.T, s *Store) (*Store, *faultState) {
	t.Helper()
	dsn, _ := testDSN()
	inner, err := pq.NewConnector(dsn + " search_path=" + testSchema)
	if err != nil {
		t.Fatal(err)
	}
	f := &faultState{}
	db := sql.OpenDB(faultConnector{inner: inner, f: f})
	db.SetMaxOpenConns(4)
	cp := *s
	cp.db = db
	return &cp, f
}

// sweepFaults runs a scenario once per statement it sends. setup prepares fresh data with the real store and returns
// the operation to run against the failing one; the operation's error is passed to check (nil check = only "no panic").
func sweepFaults(t *testing.T, name string, setup func() func(s *Store) error, mustFail bool) {
	t.Helper()
	sweepFaultsTo(t, name, setup, mustFail, 80, true)
}

// sweepFaultsTo is sweepFaults with its own limit. A scenario that works on everything of a kind in the database
// (emptying the trash visits every trashed task, including ones other tests left behind) sends a number of
// statements that depends on what ran before it, so it passes complete=false: reaching the limit then ends the sweep
// instead of failing it, the statements that matter being the first ones.
func sweepFaultsTo(t *testing.T, name string, setup func() func(s *Store) error, mustFail bool, limit int64, complete bool) {
	t.Helper()
	real := requireDB(t)
	for n := int64(1); n <= limit; n++ {
		op := setup()
		fs, f := faultyStore(t, real)
		f.failAt = n
		err := op(fs)
		fs.db.Close() // one pool per attempt: left open they would use up the database's connections
		if !f.tripped.Load() {
			return // ran to the end without reaching statement n: every statement has been failed once
		}
		if mustFail && err == nil {
			t.Errorf("%s: statement %d failed and the call reported success", name, n)
		}
	}
	if !complete {
		return
	}
	t.Fatalf("%s: still failing at statement %d; raise the limit", name, limit)
}
