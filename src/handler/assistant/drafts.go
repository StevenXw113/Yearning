package assistant

import (
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"Yearning-go/src/handler/common"
	"Yearning-go/src/handler/personal"
	"Yearning-go/src/lib/assistantcrypto"
	"Yearning-go/src/lib/dbengine"
	"Yearning-go/src/model"
	"github.com/cookieY/yee"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type draftSnapshot struct {
	SQL          string `json:"sql"`
	SourceID     string `json:"source_id"`
	Database     string `json:"data_base"`
	Table        string `json:"table"`
	FlowID       int    `json:"flow_id"`
	FlowHMAC     string `json:"-"`
	Operation    string `json:"operation"`
	MetadataHMAC string `json:"-"`
	Dialect      string `json:"dialect,omitempty"`
}
type encryptedDraft struct {
	draftSnapshot
	FlowHMAC     string `json:"flow_hmac"`
	MetadataHMAC string `json:"metadata_hmac"`
}

func draftPurpose(session, id string, revision uint) string {
	return fmt.Sprintf("session:%s:draft:%s:revision:%d", session, id, revision)
}
func sealDraft(d *model.AssistantDraft, snapshot draftSnapshot) error {
	plain, err := json.Marshal(encryptedDraft{draftSnapshot: snapshot, FlowHMAC: snapshot.FlowHMAC, MetadataHMAC: snapshot.MetadataHMAC})
	if err != nil {
		return err
	}
	purpose := draftPurpose(d.SessionID, d.ID, d.Revision)
	d.Cipher, err = assistantcrypto.Seal(purpose, plain)
	if err != nil {
		return err
	}
	d.SQLHMAC = assistantcrypto.MAC(purpose, plain)
	return nil
}
func openDraft(d model.AssistantDraft) (draftSnapshot, error) {
	var value encryptedDraft
	p := draftPurpose(d.SessionID, d.ID, d.Revision)
	plain, err := assistantcrypto.Open(p, d.Cipher)
	if err != nil {
		return value.draftSnapshot, err
	}
	if !hmac.Equal([]byte(d.SQLHMAC), []byte(assistantcrypto.MAC(p, plain))) {
		return value.draftSnapshot, fail(6005)
	}
	if err = json.Unmarshal(plain, &value); err != nil {
		return value.draftSnapshot, err
	}
	value.draftSnapshot.FlowHMAC = value.FlowHMAC
	value.draftSnapshot.MetadataHMAC = value.MetadataHMAC
	return value.draftSnapshot, nil
}
func draftView(d model.AssistantDraft, value draftSnapshot) map[string]any {
	return map[string]any{"id": d.ID, "revision": d.Revision, "sql_hmac": d.SQLHMAC, "sql": value.SQL, "source_id": value.SourceID, "data_base": value.Database, "table": value.Table, "flow_id": value.FlowID, "operation": value.Operation, "submitted_work_id": d.SubmittedWorkID}
}
func latestDraft(tx *gorm.DB, session, id string) (*model.AssistantDraft, error) {
	var d model.AssistantDraft
	if tx.Where("session_id = ? AND id = ?", session, id).Order("revision DESC").First(&d).Error != nil {
		return nil, fail(6002)
	}
	return &d, nil
}
func GetDraft(c yee.Context) error {
	s, err := ownedSession(c)
	if err != nil {
		return respond(c, nil, err)
	}
	d, err := latestDraft(model.DB(), s.ID, c.Params("draft_id"))
	if err != nil {
		return respond(c, nil, err)
	}
	v, err := openDraft(*d)
	if err != nil {
		return respond(c, nil, err)
	}
	if _, err = allowedSource(username(c), v.SourceID, v.Operation); err != nil {
		return respond(c, nil, err)
	}
	return respond(c, draftView(*d, v), nil)
}
func orderFlowID(s *model.CoreDataSource) int {
	if model.TestChangeExempt(s) {
		return 0
	}
	return s.FlowID
}

func flowDigest(id int) (string, error) {
	if id <= 0 {
		return assistantcrypto.MAC("flow-snapshot", []byte("no-workflow")), nil
	}
	var flow model.CoreWorkflowTpl
	if model.DB().Where("id = ?", id).First(&flow).Error != nil {
		return "", fail(6005)
	}
	return assistantcrypto.MAC("flow-snapshot", flow.Steps), nil
}
func metadataDigest(meta []tableMetadata) string {
	plain, _ := json.Marshal(meta)
	return assistantcrypto.MAC("metadata-snapshot", plain)
}
func validateSnapshot(c yee.Context, v draftSnapshot) (draftSnapshot, error) {
	s, err := allowedSource(username(c), v.SourceID, v.Operation)
	if err != nil {
		return v, err
	}
	if orderFlowID(s) != v.FlowID || (v.FlowID <= 0 && !model.TestChangeExempt(s)) {
		return v, fail(6005)
	}
	kind := dbengine.For(s.DBType).Kind()
	if v.Dialect == "" && s.DBType != 0 {
		return v, fail(6005)
	}
	if v.Dialect != "" && v.Dialect != kind {
		return v, fail(6005)
	}
	if s.DBType != 0 && s.DBType != 4 {
		statement, err := parseNative(kind, v.SQL, v.Database, nil)
		if err != nil {
			return v, err
		}
		if statement.operation != v.Operation {
			return v, fail(6004)
		}
		meta, err := readTables(c.Request().Context(), s, v.Database, statement.tables)
		if err != nil {
			return v, err
		}
		statement, err = parseNative(kind, v.SQL, v.Database, meta)
		if err != nil {
			return v, err
		}
		if kind == "redis" {
			if err := redisSourceBoundary(s, v.Database, statement); err != nil {
				return v, err
			}
		}
		v.SQL, v.Table, v.Dialect = statement.text, statement.tables[0], kind
		v.MetadataHMAC = metadataDigest(meta)
		v.FlowHMAC, err = flowDigest(orderFlowID(s))
		return v, err
	}
	n, err := parseSQL(v.SQL)
	if err != nil {
		return v, err
	}
	if sqlOperation(n) != v.Operation {
		return v, fail(6004)
	}
	d, err := discoverSQL(n, v.Database)
	if err != nil {
		return v, err
	}
	meta, err := readTables(c.Request().Context(), s, v.Database, d.tables)
	if err != nil {
		return v, err
	}
	if err := validateAssignments(n, meta); err != nil {
		return v, err
	}
	m := newMapper(v.Database, meta, d, true)
	encoded, err := m.encode(n)
	if err != nil {
		return v, err
	}
	restored, err := m.decode(encoded, v.Operation)
	if err != nil {
		return v, err
	}
	if kind == "doris" {
		restored, err = normalizeSQLDialect(restored, kind)
		if err != nil {
			return v, err
		}
	}
	v.SQL = restored
	v.MetadataHMAC = metadataDigest(meta)
	v.FlowHMAC, err = flowDigest(orderFlowID(s))
	return v, err
}

type revisionRequest struct {
	Revision uint   `json:"revision"`
	SQLHMAC  string `json:"sql_hmac"`
	SQL      string `json:"sql"`
}

func ReviseDraft(c yee.Context) error {
	var req revisionRequest
	if err := bind(c, &req); err != nil {
		return respond(c, nil, err)
	}
	if err := credentialCheck(req.SQL); err != nil {
		return respond(c, nil, err)
	}
	s, err := ownedSession(c)
	if err != nil {
		return respond(c, nil, err)
	}
	previous, err := latestDraft(model.DB(), s.ID, c.Params("draft_id"))
	if err != nil {
		return respond(c, nil, err)
	}
	if previous.Revision != req.Revision || !hmac.Equal([]byte(previous.SQLHMAC), []byte(req.SQLHMAC)) || previous.SubmittedWorkID != "" {
		return respond(c, nil, fail(6005))
	}
	v, err := openDraft(*previous)
	if err != nil {
		return respond(c, nil, err)
	}
	v.SQL = req.SQL
	v, err = validateSnapshot(c, v)
	if err != nil {
		return respond(c, nil, err)
	}
	next := model.AssistantDraft{ID: previous.ID, SessionID: s.ID, Revision: previous.Revision + 1, CreatedAt: time.Now()}
	if err := sealDraft(&next, v); err != nil {
		return respond(c, nil, err)
	}
	err = model.DB().Transaction(func(tx *gorm.DB) error {
		locked, err := lockSession(tx, username(c), s.ID)
		if err != nil {
			return err
		}
		if locked.ActiveRunID != "" && locked.LeaseUntil.After(time.Now()) {
			return fail(6007)
		}
		latest, err := latestDraft(tx, s.ID, previous.ID)
		if err != nil {
			return err
		}
		if latest.Revision != previous.Revision || latest.SubmittedWorkID != "" {
			return fail(6005)
		}
		return tx.Create(&next).Error
	})
	return respond(c, draftView(next, v), err)
}

type submitRequest struct {
	Revision      uint   `json:"revision"`
	SQLHMAC       string `json:"sql_hmac"`
	Title         string `json:"title"`
	FlowID        int    `json:"flow_id"`
	LegacyExample bool   `json:"needs_dba_input"`
}

func SubmitDraft(c yee.Context) error {
	var req submitRequest
	if err := bind(c, &req); err != nil {
		return respond(c, nil, err)
	}
	if req.LegacyExample {
		return respond(c, nil, &assistantError{code: 6004, text: common.ExampleSubmissionDisabled})
	}
	key := c.Request().Header.Get("Idempotency-Key")
	parsed, err := uuid.Parse(key)
	if err != nil || parsed.Version() != 4 || parsed.String() != key {
		return respond(c, nil, fail(6005))
	}
	s, err := ownedSession(c)
	if err != nil {
		return respond(c, nil, err)
	}
	requestBytes, _ := json.Marshal(map[string]any{"session": s.ID, "draft": c.Params("draft_id"), "request": req})
	id := assistantcrypto.MAC("submission-key", []byte(username(c)+":"+key))
	fingerprint := assistantcrypto.MAC("submission-body", requestBytes)
	workID := ""
	var created *model.CoreSqlOrder
	err = model.DB().Transaction(func(tx *gorm.DB) error {
		locked, err := lockSession(tx, username(c), s.ID)
		if err != nil {
			return err
		}
		var replay model.AssistantSubmission
		err = tx.Where("id = ?", id).First(&replay).Error
		if err == nil {
			if !hmac.Equal([]byte(replay.RequestHMAC), []byte(fingerprint)) {
				return fail(6005)
			}
			workID = replay.WorkID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if locked.ActiveRunID != "" && locked.LeaseUntil.After(time.Now()) {
			return fail(6007)
		}
		d, err := latestDraft(tx, s.ID, c.Params("draft_id"))
		if err != nil {
			return err
		}
		if d.Revision != req.Revision || !hmac.Equal([]byte(d.SQLHMAC), []byte(req.SQLHMAC)) {
			return fail(6005)
		}
		v, err := openDraft(*d)
		if err != nil {
			return err
		}
		if v.Operation == "select" {
			return fail(6001)
		}
		if req.FlowID != v.FlowID {
			return fail(6005)
		}
		if _, err := allowedSource(username(c), v.SourceID, v.Operation); err != nil {
			return err
		}
		if d.SubmittedWorkID != "" {
			workID = d.SubmittedWorkID
			return tx.Create(&model.AssistantSubmission{ID: id, SessionID: s.ID, RequestHMAC: fingerprint, WorkID: workID}).Error
		}
		// Refresh metadata before creation; no model or business SQL runs here.
		fresh, err := validateSnapshot(c, v)
		if err != nil {
			return err
		}
		if fresh.MetadataHMAC != v.MetadataHMAC || fresh.FlowHMAC != v.FlowHMAC {
			return fail(6005)
		}
		order, err := personal.CreateAssistantOrder(c, tx, personal.AssistantOrderRequest{SourceID: v.SourceID, Database: v.Database, Table: v.Table, SQL: v.SQL, Title: strings.TrimSpace(req.Title), FlowID: uint(v.FlowID), FlowHMAC: v.FlowHMAC})
		if errors.Is(err, personal.ErrAssistantOrderForbidden) {
			return fail(6002)
		}
		if errors.Is(err, personal.ErrAssistantOrderFlowStale) {
			return fail(6005)
		}
		if err != nil {
			return err
		}
		workID = order.WorkId
		if err := tx.Model(d).Update("submitted_work_id", workID).Error; err != nil {
			return err
		}
		if err := tx.Create(&model.AssistantSubmission{ID: id, SessionID: s.ID, RequestHMAC: fingerprint, WorkID: workID}).Error; err != nil {
			return err
		}
		created = order
		return nil
	})
	if err != nil {
		return respond(c, nil, err)
	}
	if created != nil {
		personal.NotifyAssistantOrder(created)
	}
	return respond(c, map[string]any{"work_id": workID, "display_number": workID, "path": "/server/order/common/detail/" + url.PathEscape(workID)}, nil)
}
