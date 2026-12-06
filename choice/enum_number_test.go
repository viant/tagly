package choice

import (
	"reflect"
	"strings"
	"testing"
)

func TestGoJayIntScalarInput(t *testing.T) {
	plan, err := ParseEnum(pacingAliasTag+` enumNumber:"gojayInt"`, reflect.TypeOf((*pacingAlias)(nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ token, want string }{
		{"0.5", `"ASAP"`}, {"1.0", `"SPEND_EVENLY"`}, {"1.5", `"SPEND_EVENLY"`},
		{"1.9", `"SPEND_EVENLY"`}, {"1e0", `"SPEND_EVENLY"`}, {"0e0", `"ASAP"`},
		{"10e-1", `"ASAP"`}, {"1e-1", `"ASAP"`}, {"0.15e1", `"SPEND_EVENLY"`},
		{`"Even"`, `"SPEND_EVENLY"`}, {"null", "null"},
	} {
		got, err := plan.DecodeJSON([]byte(tc.token))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s (%v), want %s", tc.token, got, err, tc.want)
		}
	}
	for _, token := range []string{"2.1", "1.5e1", "-0", "-0.5", "-0e0", "9223372036854775808", `"1.5"`, "true", "1.5 0"} {
		if _, err := plan.DecodeJSON([]byte(token)); err == nil {
			t.Errorf("accepted %s", token)
		}
	}
	if plan.InputDomain().NumberDescription == "" || plan.WireType(false) != "string" {
		t.Fatal("expected numeric input documentation and literal output")
	}
	plain, err := ParseEnum(pacingAliasTag, reflect.TypeOf(""))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plain.DecodeJSON([]byte("1.5")); err == nil || plain.InputDomain().NumberDescription != "" {
		t.Fatal("plain scalar enum accepted fractional input or advertised the option")
	}
}

func TestGoJayIntRequiresClosedStringScalar(t *testing.T) {
	for _, tc := range []struct {
		tag reflect.StructTag
		typ reflect.Type
	}{
		{`enumNumber:"gojayInt"`, reflect.TypeOf("")},
		{pacingAliasTag + ` enumNumber:"unknown"`, reflect.TypeOf("")},
		{pacingAliasTag + ` enumNumber:"gojayInt" enumUnknownInteger:"0"`, reflect.TypeOf("")},
		{pacingAliasTag + ` enumNumber:"gojayInt"`, reflect.TypeOf(0)},
		{`choice:"ASAP" mcpEnum:"true" enumNumber:"gojayInt" enumAccept:"literal"`, reflect.TypeOf([]string{})},
	} {
		if _, err := ParseEnum(tc.tag, tc.typ); err == nil {
			t.Errorf("accepted %s on %v", tc.tag, tc.typ)
		}
	}
}

func TestIntOrFloat64ScalarInput(t *testing.T) {
	plan, err := ParseEnum(pacingAliasTag+` enumNumber:"intOrFloat64"`, reflect.TypeOf((*pacingAlias)(nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ raw, want string }{
		{"-0", `"ASAP"`}, {"0e0", `"ASAP"`}, {"1e-6000", `"ASAP"`}, {"10e-1", `"SPEND_EVENLY"`}, {"0.1e1", `"SPEND_EVENLY"`}, {"100e-2", `"SPEND_EVENLY"`}, {"1.0", `"SPEND_EVENLY"`}, {"1.0000000000000001", `"SPEND_EVENLY"`}, {"0.99999999999999999", `"SPEND_EVENLY"`}, {"1." + strings.Repeat("0", 2000), `"SPEND_EVENLY"`}, {"null", "null"}, {`"Even"`, `"SPEND_EVENLY"`}, {`"0"`, `"ASAP"`},
	} {
		got, err := plan.DecodeJSON([]byte(tc.raw))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: got %s %v; want %s", tc.raw, got, err, tc.want)
		}
	}
	for _, raw := range []string{"-0.0", "-0e0", "-1e-6000", "5e-324", "1.0000000000000002", "0.9999999999999999", "2", "1.5", "0.5", "-0.5", "1e100000", "9223372036854775807", "-9223372036854775808", "9223372036854775808", "18446744073709551616", "01", ".0", "1 0", "true", "{}", "[]"} {
		if _, err := plan.DecodeJSON([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	if !strings.Contains(plan.InputDomain().NumberDescription, "binary64") || plan.WireType(false) != "string" {
		t.Fatal("wrong discovery contract")
	}
}
