package contexts

import "testing"

func TestValidStartURL(t *testing.T) {
	cases := []struct {
		raw  string
		want bool
	}{
		{"https://my-org.awsapps.com/start", true},
		{"https://x.awsapps.com/start#frag", true},
		{"http://my-org.awsapps.com/start", false},
		{"ftp://host/start", false},
		{"https://", false},
		{"my-org.awsapps.com/start", false},
		{"", false},
	}
	for _, c := range cases {
		if got := validStartURL(c.raw); got != c.want {
			t.Errorf("validStartURL(%q) = %v, want %v", c.raw, got, c.want)
		}
	}
}
