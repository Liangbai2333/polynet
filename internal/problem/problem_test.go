package problem

import (
	"errors"
	"fmt"
	"testing"
)

func TestErrorString(t *testing.T) {
	cause := errors.New("disk full")
	err := &Error{
		Problems: []Problem{
			{Code: InvalidConfig, Params: map[string]string{ParamReason: ReasonMissing, ParamField: "networks[0].name"}},
			{Code: NetworkExists, Params: map[string]string{ParamNetwork: "home"}},
		},
		Err: cause,
	}
	want := "invalid_config field=networks[0].name reason=missing; network_exists network=home: disk full"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, cause) {
		t.Error("errors.Is(err, cause) = false, want true")
	}
}

func TestErrorsAs(t *testing.T) {
	err := fmt.Errorf("remove: %w", New(NetworkNotFound, map[string]string{ParamNetwork: "lab"}))
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatal("errors.As found no *Error")
	}
	if len(pe.Problems) != 1 || pe.Problems[0].Code != NetworkNotFound || pe.Problems[0].Params[ParamNetwork] != "lab" {
		t.Errorf("problems = %v", pe.Problems)
	}
	if got, want := err.Error(), "remove: network_not_found network=lab"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
