package queryguard

import "engine/internal/sqltext"

type PostgresRelation struct {
	Schema, Name string
	Declaration  bool
}

// PostgresRelationNames is evidence discovery only; it never authorizes SQL.
func PostgresRelationNames(t []sqltext.Token, schema string, write bool) ([]PostgresRelation, error) {
	refs, err := relationReferences(t, write)
	if err != nil {
		return nil, err
	}
	var out []PostgresRelation
	for _, ref := range refs {
		ns := ref.Schema
		if ns == "" {
			ns = schema
		}
		out = append(out, PostgresRelation{ns, ref.Name, ref.declaration})
	}
	return out, nil
}
