package mongodb

import "testing"

func TestQuerySafetyBoundary(t *testing.T) {
	for _, text := range []string{
		`{"find":"users","filter":{"$or":[{"$where":"true"}]}}`,
		`{"aggregate":"users","pipeline":[{"$project":{"x":{"$function":{"body":"f","args":[],"lang":"js"}}}}]}`,
		`{"aggregate":"users","pipeline":[{"$facet":{"nested":[{"$merge":"backup"}]}}]}`,
		`{"aggregate":"users","pipeline":[{"$lookup":{"from":"x","pipeline":[{"$out":"backup"}],"as":"x"}}]}`,
		`{"explain":{"update":"users","updates":[{"q":{"a":1},"u":{"$set":{"a":2}}}]}}`,
		`{"explain":{"aggregate":"users","pipeline":[{"$merge":"backup"}]}}`,
		`{"explain":{}}`,
		`{"explain":1}`,
		`{"getMore":123,"collection":"users"}`,
		`{"killCursors":"users","cursors":[123]}`,
		`{"Find":"users"}`,
		`{"listcollections":1}`,
	} {
		t.Run(text, func(t *testing.T) {
			if err := ValidateQuery(cmd(text)); err == nil {
				t.Fatal("unsafe or unsupported query accepted")
			}
		})
	}
}

func TestWriteCommandSpellingAndFields(t *testing.T) {
	for _, text := range []string{
		`{"Update":"users","updates":[{"q":{"a":1},"u":{"$set":{"a":2}}}]}`,
		`{"createindexes":"users","indexes":[{"key":{"a":1},"name":"a_1"}]}`,
		`{"dropdatabase":1}`,
		`{"update":"users","UPDATES":[{"q":{"a":1},"u":{"$set":{"a":2}}}]}`,
		`{"update":"users","updates":[{"Q":{"a":1},"u":{"$set":{"a":2}}}]}`,
		`{"findAndModify":"users","Query":{"a":1},"update":{"$set":{"a":2}}}`,
		`{"update":"users","updates":[{"q":1,"u":{"$set":{"a":2}}}]}`,
	} {
		t.Run(text, func(t *testing.T) {
			if _, err := Validate(cmd(text)); err == nil {
				t.Fatal("unsupported spelling or invalid filter accepted")
			}
		})
	}
}

func TestValidatorsRejectDuplicateBSONKeys(t *testing.T) {
	for _, text := range []string{
		`{"find":"users","find":"other"}`,
		`{"find":"users","Filter":{},"filter":{"a":1}}`,
		`{"find":"users","filter":{"a":1,"a":2}}`,
		`{"explain":{"find":"users","filter":{"a":1,"A":2}}}`,
	} {
		if err := ValidateQuery(cmd(text)); err == nil {
			t.Errorf("duplicate query document accepted: %s", text)
		}
	}
	for _, text := range []string{
		`{"insert":"users","documents":[{"a":1,"a":2}]}`,
		`{"update":"users","updates":[{"q":{"a":1},"q":{},"u":{"$set":{"a":2}}}]}`,
		`{"update":"users","updates":[{"q":{"a":1},"Q":{},"u":{"$set":{"a":2}}}]}`,
	} {
		if _, err := Validate(cmd(text)); err == nil {
			t.Errorf("duplicate write document accepted: %s", text)
		}
	}
}
