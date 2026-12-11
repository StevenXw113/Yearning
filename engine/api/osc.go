package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// OSC uses engine-owned jobs because online schema changes outlive HTTP requests.
// All instances share a durable journal. Missing evidence never permits replay.
type OSCRequest struct {
	Version   int          `json:"version"`
	Operation string       `json:"operation"` // validate, start, status, cancel
	JobID     string       `json:"job_id"`
	Execution *ExecRequest `json:"execution,omitempty"`
	Options   string       `json:"options,omitempty"`
	Actor     string       `json:"actor,omitempty"`
	Revision  uint         `json:"revision"`
}
type OSCReply struct {
	Ok              bool   `json:"ok"`
	Error           string `json:"error"`
	JobID           string `json:"job_id"`
	State           string `json:"state"` // not_started, running, succeeded, unknown
	Progress        string `json:"progress,omitempty"`
	Owner           string `json:"owner,omitempty"`
	Epoch           int64  `json:"epoch,omitempty"`
	CancelRequested bool   `json:"cancel_requested,omitempty"`
	Evidence        string `json:"evidence,omitempty"`
	Actor           string `json:"actor,omitempty"`
	OrderDigest     string `json:"order_digest,omitempty"`
}

// OSCOrderDigest binds a recovered result to the exact approved order revision.
func OSCOrderDigest(id, source, database, statement string, revision uint) string {
	text, _ := json.Marshal(struct {
		ID, Source, Database, SQL string
		Revision                  uint
	}{id, source, database, statement, revision})
	h := sha256.Sum256(text)
	return hex.EncodeToString(h[:])
}

func (r *OSCReply) GetError() string {
	if r == nil {
		return "empty OSC reply"
	}
	return r.Error
}
