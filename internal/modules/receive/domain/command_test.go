package domain

import "testing"

func TestParseCommand(t *testing.T) {
	const ulid = "01JG8Z3W5V7Q8M9N0P1R2S3T4V"
	cases := []struct {
		in     string
		ok     bool
		action CommandAction
		reason string
	}{
		{"ok " + ulid, true, ActionApprove, ""},
		{"/OK " + ulid, true, ActionApprove, ""},
		{"approve " + ulid, true, ActionApprove, ""},
		{"deny " + ulid + " 风险太高", true, ActionDeny, "风险太高"},
		{"done " + ulid, true, ActionDone, ""},
		{"ok 好的", false, "", ""},
		{"ok", false, "", ""},
		{"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4", false, "", ""},   // 25 位
		{"ok 01JG8Z3W5V7Q8M9N0P1R2S3T4VZ", false, "", ""}, // 27 位
		{"ok 01JG8Z3W5V7Q8M9N0P1R2S3T!", false, "", ""},   // 非法字符
		{"hello " + ulid, false, "", ""},
	}
	for _, c := range cases {
		got, ok := ParseCommand(c.in)
		if ok != c.ok {
			t.Fatalf("%q: ok=%v want %v", c.in, ok, c.ok)
		}
		if !ok {
			continue
		}
		if got.Action != c.action || got.SessionID != ulid || got.Reason != c.reason {
			t.Fatalf("%q: got %+v", c.in, got)
		}
	}
}
