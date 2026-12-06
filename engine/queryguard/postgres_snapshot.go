package queryguard

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"engine/internal/sqltext"
	"strings"
)

type PostgresObject struct {
	Schema         string `json:"schema"`
	Name           string `json:"name"`
	OID            uint64 `json:"oid"`
	DefinitionHash string `json:"definition_hash"`
}

// PostgresSnapshot binds trusted relation identities and definitions to a
// review. It detects replacement/drift; it does not eliminate concurrent DDL.
func PostgresSnapshot(ctx context.Context, db Queryer, text, schema string, write bool) (string, []PostgresObject, string, error) {
	safeSQL, err := prepare(ctx, db, text, schema, "postgres", write)
	if err != nil {
		return "", nil, "", err
	}
	var mode string
	if err := db.QueryRowContext(ctx, "SHOW standard_conforming_strings").Scan(&mode); err != nil {
		return "", nil, "", ErrMetadataUnavailable
	}
	t, err := sqltext.Scan(safeSQL, sqltext.Options{Dialect: sqltext.Postgres, EscapeStrings: strings.EqualFold(mode, "off")})
	if err != nil {
		return "", nil, "", errUnsafe
	}
	refs, err := relationReferences(t, write)
	if err != nil {
		return "", nil, "", errUnsafe
	}
	objects := make([]PostgresObject, 0, len(refs))
	for _, ref := range refs {
		obj := PostgresObject{Schema: ref.Schema, Name: ref.Name}
		if obj.Schema == "" {
			obj.Schema = schema
		}
		if ref.declaration {
			if err := db.QueryRowContext(ctx, `SELECT oid::bigint, md5(jsonb_build_array(oid,nspowner,nspacl)::text) FROM pg_catalog.pg_namespace WHERE nspname=$1`, obj.Schema).Scan(&obj.OID, &obj.DefinitionHash); err != nil {
				return "", nil, "", ErrMetadataUnavailable
			}
		} else {
			qualified := `"` + strings.ReplaceAll(obj.Schema, `"`, `""`) + `"."` + strings.ReplaceAll(obj.Name, `"`, `""`) + `"`
			if err := db.QueryRowContext(ctx, `SELECT c.oid::bigint, md5(jsonb_build_array(c.oid,c.relowner,c.relkind,c.relrowsecurity,c.relpersistence,c.relacl,c.reloptions,
 (SELECT jsonb_agg(jsonb_build_array(a.attnum,a.attname,a.atttypid,a.atttypmod,a.attcollation,a.attnotnull,a.attidentity,a.attgenerated,a.attisdropped,d.adbin::text) ORDER BY a.attnum) FROM pg_catalog.pg_attribute a LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attrelid=c.oid AND a.attnum>0),
 (SELECT jsonb_agg(jsonb_build_array(co.oid,co.contype,co.convalidated,co.conbin::text,co.conkey,co.confrelid) ORDER BY co.oid) FROM pg_catalog.pg_constraint co WHERE co.conrelid=c.oid),
 (SELECT jsonb_agg(jsonb_build_array(i.indexrelid,pg_catalog.pg_get_indexdef(i.indexrelid),i.indisvalid,i.indisready) ORDER BY i.indexrelid) FROM pg_catalog.pg_index i WHERE i.indrelid=c.oid),
 (SELECT jsonb_agg(jsonb_build_array(tr.oid,tr.tgfoid,tr.tgenabled) ORDER BY tr.oid) FROM pg_catalog.pg_trigger tr WHERE tr.tgrelid=c.oid)
 )::text) FROM pg_catalog.pg_class c WHERE c.oid=pg_catalog.to_regclass($1)`, qualified).Scan(&obj.OID, &obj.DefinitionHash); err != nil {
				return "", nil, "", ErrMetadataUnavailable
			}
		}
		objects = append(objects, obj)
	}
	encoded, err := json.Marshal(objects)
	if err != nil {
		return "", nil, "", err
	}
	hash := sha256.Sum256(encoded)
	return safeSQL, objects, hex.EncodeToString(hash[:]), nil
}
