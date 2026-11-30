package config

import (
	"os"
	"testing"
)

func TestLoginTurnstileOverrideIsOptionalAndInvalidValuesFailClosed(t *testing.T) {
	t.Setenv("LOGIN_TURNSTILE_REQUIRED", "")
	if err := os.Unsetenv("LOGIN_TURNSTILE_REQUIRED"); err != nil {
		t.Fatal(err)
	}
	if Load().LoginTurnstileRequired != nil {
		t.Fatal("unset override changed automatic Turnstile enforcement")
	}

	for _, test := range []struct {
		name  string
		value string
		want  *bool
	}{
		{name: "empty preserves automatic enforcement", value: ""},
		{name: "explicit opt out", value: "false", want: boolPointer(false)},
		{name: "explicit requirement", value: "true", want: boolPointer(true)},
		{name: "trimmed true", value: " true ", want: boolPointer(true)},
		{name: "invalid fails closed", value: "invalid", want: boolPointer(true)},
		{name: "whitespace fails closed", value: " ", want: boolPointer(true)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("LOGIN_TURNSTILE_REQUIRED", test.value)
			got := Load().LoginTurnstileRequired
			if test.want == nil {
				if got != nil {
					t.Fatal("empty override did not preserve automatic enforcement")
				}
				return
			}
			if got == nil || *got != *test.want {
				t.Fatal("login challenge override loaded incorrectly")
			}
		})
	}
}

func boolPointer(value bool) *bool { return &value }
