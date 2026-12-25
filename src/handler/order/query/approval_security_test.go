package query

import (
	"Yearning-go/internal/handlertest"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"Yearning-go/src/i18n"
	"Yearning-go/src/lib/factory"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The store evaluates the actual UPDATE sent by GORM, including the authorization
// predicates, and serializes writes as a database does for one order row.
type approvalStore struct {
	mu     sync.Mutex
	status int
	err    error
}

func (*approvalStore) PrepareContext(context.Context, string) (*sql.Stmt, error) {
	return nil, errors.New("unexpected prepare")
}
func (*approvalStore) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected query")
}
func (*approvalStore) QueryRowContext(context.Context, string, ...any) *sql.Row { return nil }
func (s *approvalStore) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	if !strings.Contains(query, "username <> ?") || len(args) < 4 {
		return nil, errors.New("missing self-review guard")
	}
	n := len(args)
	owner := "requester"
	if args[n-2] == "own" {
		owner = "admin"
	}
	if args[n-3] != "admin" || args[n-3] == owner || args[n-2] != "target" && args[n-2] != "own" || args[n-1] != 1 || s.status != 1 || !strings.Contains(query, "`assigned`=?") {
		return approvalResult(0), nil
	}
	for i, arg := range args[:n-3] {
		if strings.Contains(query[:strings.Index(query, " WHERE")], "`status`") && (arg == 2 || arg == 4) {
			s.status = args[i].(int)
			break
		}
	}
	return approvalResult(1), nil
}

type approvalResult int64

func (r approvalResult) LastInsertId() (int64, error) { return 0, nil }
func (r approvalResult) RowsAffected() (int64, error) { return int64(r), nil }

func approvalTestDB(t *testing.T, store gorm.ConnPool) {
	t.Helper()
	db, err := gorm.Open(mysql.New(mysql.Config{Conn: store, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, SkipDefaultTransaction: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Callback().Query().Replace("gorm:query", func(tx *gorm.DB) {
		if roles, ok := tx.Statement.Dest.(*[]model.CoreMemberRole); ok {
			*roles = []model.CoreMemberRole{{Role: "system_admin"}}
			tx.RowsAffected = 1
		}
		if ac, ok := tx.Statement.Dest.(*model.CoreMember); ok {
			*ac = model.CoreMember{ID: 1, Username: "admin"}
			tx.RowsAffected = 1
		}
	}); err != nil {
		t.Fatal(err)
	}
	old := model.DB()
	model.UseDB(db)
	t.Cleanup(func() { model.UseDB(old) })
}

type cleanupStore struct {
	approvalStore
	username string
	err      error
	called   bool
}

func (s *cleanupStore) ExecContext(_ context.Context, query string, args ...any) (sql.Result, error) {
	s.called = true
	if !strings.HasPrefix(query, "DELETE FROM `core_query_orders`") || !strings.Contains(query, "username = ? AND status = ?") || !strings.Contains(query, "NOT EXISTS (SELECT 1 FROM core_query_records WHERE core_query_records.work_id = core_query_orders.work_id)") || len(args) != 2 || args[0] != s.username || args[1] != 3 {
		return nil, errors.New("unscoped deletion")
	}
	if s.err != nil {
		return nil, s.err
	}
	return approvalResult(1), nil
}

func TestQueryCleanupStaysWithinCurrentUser(t *testing.T) {
	old := model.C.General
	t.Cleanup(func() { model.C.General = old })
	model.C.General.SecretKey = "query-cleanup-test-secret"
	i18n.MakeBuild(i18n.CN)
	for _, failure := range []bool{false, true} {
		s := &cleanupStore{username: "alice"}
		if failure {
			s.err = errors.New("storage unavailable")
		}
		approvalTestDB(t, s)
		token, err := factory.JwtAuth(factory.Token{Username: "alice"})
		if err != nil {
			t.Fatal(err)
		}
		app := yee.New()
		app.Use(handlertest.Claims)
		app.DELETE("/cleanup", QueryDeleteEmptyRecord)
		for i := 0; i < 3; i++ {
			req := httptest.NewRequest(http.MethodDelete, "/cleanup?username=bob", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if !s.called || rec.Code != http.StatusOK {
				t.Fatalf("unexpected deletion response: %d %s", rec.Code, rec.Body.String())
			}
			if failure == strings.Contains(rec.Body.String(), "1200") {
				t.Fatalf("wrong success status: %s", rec.Body.String())
			}
		}
	}
}

func TestQueryApprovalRejectsInvalidAndRepeatedTransitions(t *testing.T) {
	for _, tc := range []struct {
		name, work, user string
		initial, target  int
		dbErr            error
	}{
		{"other reviewer", "target", "intruder", 1, 2, nil},
		{"unknown order", "missing", "admin", 1, 2, nil},
		{"empty work id", "", "admin", 1, 2, nil},
		{"sql payload work id", "target' OR 1=1 --", "admin", 1, 2, nil},
		{"empty user", "target", "", 1, 2, nil},
		{"ended order", "target", "admin", 3, 2, nil},
		{"rejected order", "target", "admin", 4, 2, nil},
		{"invalid target", "target", "admin", 1, 3, nil},
		{"database error", "target", "admin", 1, 2, errors.New("unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &approvalStore{status: tc.initial, err: tc.dbErr}
			approvalTestDB(t, s)
			if updateQueryApproval(tc.work, tc.user, tc.target) {
				t.Fatal("unauthorized transition succeeded")
			}
			if s.status != tc.initial {
				t.Fatal("denied operation modified order")
			}
		})
	}
	for _, status := range []int{2, 4} {
		s := &approvalStore{status: 1}
		approvalTestDB(t, s)
		if !updateQueryApproval("target", "admin", status) {
			t.Fatal("valid transition rejected")
		}
		if updateQueryApproval("target", "admin", status) {
			t.Fatal("duplicate transition succeeded")
		}
	}
}

func TestSuperUserQueryReviewRequiresIndependentDecision(t *testing.T) {
	s := &approvalStore{status: 1}
	approvalTestDB(t, s)
	if updateQueryApproval("own", "admin", 2) || !updateQueryApproval("target", "admin", 2) || s.status != 2 || updateQueryApproval("target", "admin", 4) {
		t.Fatal("invalid administrator review transition")
	}
}

func TestQueryApprovalConcurrentAgreeReject(t *testing.T) {
	s := &approvalStore{status: 1}
	approvalTestDB(t, s)
	var successes atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(status int) {
			defer wg.Done()
			<-start
			if updateQueryApproval("target", "admin", status) {
				successes.Add(1)
			}
		}(2 + 2*(i%2))
	}
	close(start)
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("got %d successful transitions, want exactly one", successes.Load())
	}
}
