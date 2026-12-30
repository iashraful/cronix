package main

import "testing"

func TestInsecurePasswordWarning(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		wantMsg bool
	}{
		{"unset", "", true},
		{"default", "admin", true},
		{"strong", "s3cret-pass", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CRONIX_PASSWORD", tc.value)
			got := insecurePasswordWarning()
			if (got != "") != tc.wantMsg {
				t.Errorf("warning=%q, want warning=%v", got, tc.wantMsg)
			}
		})
	}
}
