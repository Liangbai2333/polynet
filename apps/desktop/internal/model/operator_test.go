package model_test

import (
	"testing"

	. "github.com/liangbai2333/polynet/apps/desktop/internal/model"
	"github.com/liangbai2333/polynet/internal/problem"
)

// accounts are names of accounts, with what is behind --operator in the command, "" if there
// is no command. Windows does not allow all of them.
var accounts = []struct {
	name, quoted string
	cmd          bool // whether it is the same name for cmd
}{
	{"alice", `alice`, true},
	{"alice.smith-2_b", `alice.smith-2_b`, true},
	{`OFFICE\alice`, `OFFICE\alice`, true},
	{"李雷", `李雷`, true},
	{`公司\李雷`, `公司\李雷`, true},
	{"Alice Smith", `"Alice Smith"`, true},
	{`OFFICE\Alice Smith`, `"OFFICE\Alice Smith"`, true},
	{"李 雷", `"李 雷"`, true},
	{"O'Brien", `"O'Brien"`, true},
	{"O’Brien", `"O’Brien"`, true},
	{"''", `"''"`, true},
	{"a&calc", `"a&calc"`, true},
	{"a & calc", `"a & calc"`, true},
	{"a;calc", `"a;calc"`, true},
	{"a|calc", `"a|calc"`, true},
	{"a>b", `"a>b"`, true},
	{"a^b", `"a^b"`, true},
	{"a,b", `"a,b"`, true},
	{"(calc)", `"(calc)"`, true},
	{"{calc}", `"{calc}"`, true},
	{"@a", `"@a"`, true},
	{"#a", `"#a"`, true},
	{"a!b!", `"a!b!"`, true},
	{"-a", `"-a"`, true},
	{"–a", `"–a"`, true}, // PowerShell takes any dash for a hyphen
	{"1kb", `"1kb"`, true},
	{"0x10", `"0x10"`, true},
	{"$env:USERNAME", "\"`$env:USERNAME\"", false},
	{"$(calc)", "\"`$(calc)\"", false},
	{"$(calc) & calc", "\"`$(calc) & calc\"", false},
	{"a`b", "\"a``b\"", false},
	{"a`", "\"a``\"", false},
	{"a” & calc “b", "\"a`” & calc `“b\"", false},
	{"„a", "\"`„a\"", false},

	{"", "", false},
	{`a" & calc & "b`, "", false},
	{"%PATH%", "", false},
	{"100%", "", false},
	{"a\nb", "", false},
	{"a\rcalc\r", "", false},
	{"a\x1b[31m", "", false},
	{"a\u202eb", "", false},
	{"a\u00a0b", "", false},
	{`OFFICE\`, "", false},
	{"S-1-5-21-1-2-3-1001", "", false},
}

func TestCommandToAllow(t *testing.T) {
	for _, tt := range accounts {
		want := ""
		if tt.quoted != "" {
			want = "polynet install --operator " + tt.quoted
		}
		if got := CommandToAllow(tt.name); got != want {
			t.Errorf("%q: %s, want %s", tt.name, got, want)
		}
	}
}

// TestUser: only the daemon knows how it knows this account.
func TestUser(t *testing.T) {
	denied := []Problem{{Code: problem.PermissionDenied, Params: map[string]string{problem.ParamUser: `OFFICE\alice`}}}
	for _, tt := range []struct {
		err  *DaemonError
		want string
	}{
		{&DaemonError{Kind: NotAllowed, Problems: denied}, `OFFICE\alice`},
		{&DaemonError{Kind: NotAllowed}, ""},
		{&DaemonError{Kind: Refused, Problems: denied}, ""},
		{nil, ""},
	} {
		if got := tt.err.User(); got != tt.want {
			t.Errorf("%+v: %q, want %q", tt.err, got, tt.want)
		}
	}
}
