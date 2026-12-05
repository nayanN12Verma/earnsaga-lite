package offers

import "testing"

func TestCleanInstructions(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"br becomes new line", "Install the app<br>Open it", "Install the app\nOpen it"},
		{"br variants", "A<BR/>B<br />C< br >D", "A\nB\nC\nD"},
		{"many breaks are collapsed", "A<br><br><br><br>B", "A\n\nB"},
		{"trims", "  <br>Hello<br>  ", "Hello"},
		{"script tag stays inert text", "<script>alert(1)</script>", "<script>alert(1)</script>"},
		{"empty", "", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := CleanInstructions(test.raw); got != test.want {
				t.Fatalf("CleanInstructions(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}
