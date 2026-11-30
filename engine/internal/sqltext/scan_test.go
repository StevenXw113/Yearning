package sqltext

import "testing"

func TestSplitDialectBoundaries(t *testing.T) {
	for _, c := range []struct {
		text    string
		options Options
		count   int
		bad     bool
	}{
		{"SELECT ';'; SELECT 2", Options{Dialect: MySQL}, 2, false},
		{"SELECT 'a'';b'; /* ; */ SELECT 2", Options{Dialect: MySQL}, 2, false},
		{"DO $body$ BEGIN PERFORM 1; END $body$; SELECT 2", Options{Dialect: Postgres}, 2, false},
		{"/* outer /* inner */ ; */ SELECT 1", Options{Dialect: Postgres}, 1, false},
		{`SELECT E'a\';b'; SELECT 2`, Options{Dialect: Postgres}, 2, false},
		{"SELECT 'a\\'; SELECT 2", Options{Dialect: MySQL, NoBackslashEscapes: true}, 2, false},
		{"SELECT 1 /*! ; DROP TABLE t */", Options{Dialect: MySQL}, 0, true},
		{"SELECT 'bad", Options{Dialect: MySQL}, 0, true},
		{"SELECT (1", Options{Dialect: MySQL}, 0, true},
		{"-- comment only", Options{Dialect: MySQL}, 0, false},
	} {
		got, err := Split(c.text, c.options)
		if (err != nil) != c.bad || !c.bad && len(got) != c.count {
			t.Errorf("%q: count=%d err=%v", c.text, len(got), err)
		}
	}
}
