package network

import "testing"

func TestParseBypassPerms(t *testing.T) {
	tests := []struct {
		input string
		want  BypassPerms
	}{
		{"", BypassPerms{}},
		{"network", BypassPerms{Network: true}},
		{"filesystem", BypassPerms{Filesystem: true}},
		{"toolcalls", BypassPerms{ToolCalls: true}},
		{"network,filesystem", BypassPerms{Network: true, Filesystem: true}},
		{"network,filesystem,toolcalls", BypassPerms{Network: true, Filesystem: true, ToolCalls: true}},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseBypassPerms(tt.input)
			if err != nil {
				t.Fatalf("ParseBypassPerms(%q) error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("ParseBypassPerms(%q) = %+v, want %+v", tt.input, got, tt.want)
			}
		})
	}
}

func TestParseBypassPermsInvalid(t *testing.T) {
	_, err := ParseBypassPerms("network,bogus")
	if err == nil {
		t.Error("expected error for unknown bypass key")
	}
}
