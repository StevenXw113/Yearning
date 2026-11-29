package db

import (
	"Yearning-go/src/lib/enc"
	"Yearning-go/src/model"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

// TLS patches distinguish omitted fields (preserve) from explicit empty strings
// (clear). The list never returns the stored TLS material.
type tlsFields map[string]bool

type sourceMutation struct {
	CommonDBPost
	tls tlsFields
}

func (u *sourceMutation) UnmarshalJSON(data []byte) error {
	// Reuse the shared strict connection decoder unchanged.
	if err := json.Unmarshal(data, &u.CommonDBPost); err != nil {
		return err
	}
	var envelope struct {
		DB map[string]json.RawMessage `json:"db"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return errors.New("invalid datasource request")
	}
	u.tls = make(tlsFields)
	for name, raw := range envelope.DB {
		switch field := strings.ToLower(name); field {
		case "ca_file", "cert", "key_file":
			var value string
			if string(raw) == "null" || json.Unmarshal(raw, &value) != nil {
				return errors.New("TLS fields must be strings; omit to preserve or send an empty string to clear")
			}
			u.tls[field] = true
		}
	}
	return nil
}

func (fields tlsFields) apply(updates map[string]interface{}, ca, cert, key string) {
	for name, value := range map[string]string{"ca_file": ca, "cert": cert, "key_file": key} {
		if fields[name] {
			updates[name] = value
		}
	}
}

// /manage/db is protected by JWT and SuperManageGroup. Only this admin handler
// resolves source_id to credentials; the transient source keeps the submitted
// connection and never copies the saved legacy address or engine configuration.
func prepareConnectionTest(u *sourceMutation) error {
	if u.DB.SourceId == "" {
		return nil
	}
	var saved model.CoreDataSource
	if err := model.DB().Select("source_id,password,ca_file,cert,key_file").Where("source_id = ?", u.DB.SourceId).Take(&saved).Error; err != nil || saved.SourceId == "" {
		return errors.New("unable to load saved datasource credentials")
	}
	if u.DB.Password == "" && saved.Password != "" {
		u.DB.Password = enc.Decrypt(model.C.General.SecretKey, saved.Password)
		if u.DB.Password == "" {
			return errors.New("unable to decrypt saved datasource password")
		}
	}
	if !u.tls["ca_file"] {
		u.DB.CAFile = saved.CAFile
	}
	if !u.tls["cert"] {
		u.DB.Cert = saved.Cert
	}
	if !u.tls["key_file"] {
		u.DB.KeyFile = saved.KeyFile
	}
	return nil
}

// Sanitize before ERR_COMMON_MESSAGE logs or returns a connector error. Keep
// useful driver diagnostics while removing credentials copied into messages.
func connectionTestError(err error, source *model.CoreDataSource) error {
	text := err.Error()
	for _, secret := range []string{source.Password, source.CAFile, source.Cert, source.KeyFile} {
		if secret == "" {
			continue
		}
		for _, value := range []string{secret, url.QueryEscape(secret), url.PathEscape(secret)} {
			text = strings.ReplaceAll(text, value, "[redacted]")
		}
	}
	return errors.New(text)
}
