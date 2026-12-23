package device

import "testing"

func TestParseLsLineKeepsSpacesInNames(t *testing.T) {
	for _, name := range []string{"a b", "two  spaces", "trailing ", " leading", `back\slash`} {
		for _, line := range []string{
			"drwxrws--- 2 u0_a187 media_rw 4096 2026-12-23 14:17 " + name,
			"drwxrws---  2 root   root     4096 2026-12-23 14:17:01.000 +0100 " + name,
		} {
			e, ok := parseLsLine(line+"\r", "")
			if !ok || e.relPath != name {
				t.Errorf("parseLsLine(%q) = %q, %t; want %q", line, e.relPath, ok, name)
			}
		}
	}
}
