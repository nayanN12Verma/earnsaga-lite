package survey

import "testing"

func TestValidAnswers(t *testing.T) {
	tests := []struct {
		name       string
		experience string
		vpn        string
		reason     string
		want       bool
	}{
		{"all valid", "never", "no", "earn_rewards", true},
		{"other valid combination", "many_times", "yes", "other", true},
		{"unknown experience", "sometimes", "no", "earn_rewards", false},
		{"unknown vpn answer", "never", "maybe", "earn_rewards", false},
		{"unknown reason", "never", "no", "fun", false},
		{"missing answer", "", "no", "earn_rewards", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validAnswers(test.experience, test.vpn, test.reason); got != test.want {
				t.Fatalf("validAnswers() = %v, want %v", got, test.want)
			}
		})
	}
}
