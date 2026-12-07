package audit

import (
	"regexp"
	"strings"
)

const oscIdentifier = "(?:[a-z_][a-z0-9_$]{0,63}|`[a-z_][a-z0-9_$]{0,63}`)"
const oscColumnType = `(?:(?:tinyint|smallint|mediumint|int|integer|bigint|bit|char|varchar|binary|varbinary)(?:\s*\(\s*[0-9]{1,5}\s*\))?|(?:decimal|numeric|float|double)(?:\s*\(\s*[0-9]{1,3}(?:\s*,\s*[0-9]{1,3})?\s*\))?|(?:datetime|timestamp|time)(?:\s*\(\s*[0-6]\s*\))?|date|year|bool|boolean|tinyblob|blob|mediumblob|longblob|tinytext|text|mediumtext|longtext|json)`
const oscColumnDefinition = oscIdentifier + `\s+` + oscColumnType + `(?:\s+unsigned)?(?:\s+zerofill)?(?:\s+(?:not\s+)?null)?(?:\s+auto_increment)?(?:\s+(?:first|after\s+` + oscIdentifier + `))?`
const oscIndexColumn = oscIdentifier + `(?:\s*\(\s*[0-9]{1,5}\s*\))?(?:\s+(?:asc|desc))?`
const oscIndexColumns = `\s*\(\s*` + oscIndexColumn + `(?:\s*,\s*` + oscIndexColumn + `)*\s*\)`

var oscMetadataAlter = regexp.MustCompile(`(?i)^(?:` +
	`(?:add|modify)\s+(?:column\s+)?` + oscColumnDefinition + `|` +
	`change\s+(?:column\s+)?` + oscIdentifier + `\s+` + oscColumnDefinition + `|` +
	`drop\s+(?:column\s+)?` + oscIdentifier + `|` +
	`add\s+(?:unique\s+)?(?:index|key)(?:\s+` + oscIdentifier + `)?` + oscIndexColumns + `(?:\s+using\s+(?:btree|hash))?|` +
	`add\s+primary\s+key` + oscIndexColumns + `|` +
	`drop\s+(?:index|key)\s+` + oscIdentifier + `|drop\s+primary\s+key|` +
	`rename\s+(?:index|key)\s+` + oscIdentifier + `\s+to\s+` + oscIdentifier + `|` +
	`alter\s+index\s+` + oscIdentifier + `\s+(?:visible|invisible)` + `)$`)

// Preserve the existing OSC statement scope when embedding gh-ost.
// Definitions with literals or expressions require an explicitly native order.
func safeOSCAlter(alter string) bool {
	if len(alter) == 0 || len(alter) > 16384 {
		return false
	}
	for _, ch := range alter {
		if ch < 32 || ch > 126 || strings.ContainsRune("'\"\\;/#-*+!=:@", ch) {
			return false
		}
	}
	depth, start := 0, 0
	for index, ch := range alter {
		switch ch {
		case '(':
			depth++
			if depth > 2 {
				return false
			}
		case ')':
			depth--
			if depth < 0 {
				return false
			}
		case ',':
			if depth == 0 {
				if !oscMetadataAlter.MatchString(strings.TrimSpace(alter[start:index])) {
					return false
				}
				start = index + 1
			}
		}
	}
	return depth == 0 && oscMetadataAlter.MatchString(strings.TrimSpace(alter[start:]))
}
