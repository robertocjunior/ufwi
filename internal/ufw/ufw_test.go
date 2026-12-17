package ufw

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
)

const verboseActive = `Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip

To                         Action      From
--                         ------      ----
22/tcp                     ALLOW IN    Anywhere
`

const numbered = `Status: active

     To                         Action      From
     --                         ------      ----
[ 1] 22/tcp                     ALLOW IN    Anywhere                   # ssh
[ 2] 80,443/tcp                 ALLOW IN    203.0.113.0/24             # web
[ 3] Anywhere on eth0           DENY IN     203.0.113.9
[ 4] 53                         ALLOW OUT   Anywhere                   (out)
[ 5] OpenSSH                    LIMIT IN    Anywhere                   (log)
[ 6] 22/tcp (v6)                ALLOW IN    Anywhere (v6)              # ssh
[ 7] 10.0.0.5 8080/tcp          REJECT IN   10.0.0.0/8
[ 8] 25/tcp                     DENY OUT    Anywhere                   (log-all, out) # smtp
[ 9] Anywhere on eth1           ALLOW FWD   Anywhere on eth0
`

func TestParseVerbose(t *testing.T) {
	st := ParseVerbose(verboseActive)
	if !st.Active || st.Logging != "on (low)" {
		t.Fatalf("got %+v", st)
	}
	want := Policy{Incoming: "deny", Outgoing: "allow", Routed: "disabled"}
	if st.Default != want {
		t.Fatalf("Default = %+v, want %+v", st.Default, want)
	}
	if ParseVerbose("Status: inactive\n").Active {
		t.Fatal("inactive parsed as active")
	}
}

func TestParseNumbered(t *testing.T) {
	rules := ParseNumbered(numbered)
	want := []Rule{
		{Num: 1, To: "22/tcp", Action: "ALLOW", Direction: "IN", From: "Anywhere", Comment: "ssh"},
		{Num: 2, To: "80,443/tcp", Action: "ALLOW", Direction: "IN", From: "203.0.113.0/24", Comment: "web"},
		{Num: 3, To: "Anywhere on eth0", Action: "DENY", Direction: "IN", From: "203.0.113.9"},
		{Num: 4, To: "53", Action: "ALLOW", Direction: "OUT", From: "Anywhere"},
		{Num: 5, To: "OpenSSH", Action: "LIMIT", Direction: "IN", From: "Anywhere", Log: "log"},
		{Num: 6, To: "22/tcp (v6)", Action: "ALLOW", Direction: "IN", From: "Anywhere (v6)", Comment: "ssh", V6: true},
		{Num: 7, To: "10.0.0.5 8080/tcp", Action: "REJECT", Direction: "IN", From: "10.0.0.0/8"},
		{Num: 8, To: "25/tcp", Action: "DENY", Direction: "OUT", From: "Anywhere", Comment: "smtp", Log: "log-all"},
		{Num: 9, To: "Anywhere on eth1", Action: "ALLOW", Direction: "FWD", From: "Anywhere on eth0"},
	}
	if !reflect.DeepEqual(rules, want) {
		for i := range rules {
			t.Logf("%d: %+v", i, rules[i])
		}
		t.Fatal("ParseNumbered mismatch")
	}
}

func TestParseAdded(t *testing.T) {
	out := `Added user rules (see 'ufw status' for running firewall):
ufw allow 22/tcp
ufw allow from 203.0.113.0/24 to any port 80,443 proto tcp comment 'web office'
ufw deny out 25
ufw route allow in on eth0 out on eth1
ufw limit OpenSSH
ufw allow from 10.0.0.1 port 5000 to 10.0.0.2 port 6000 proto udp
`
	rules := ParseAdded(out)
	if len(rules) != 6 {
		t.Fatalf("got %d rules", len(rules))
	}
	check := func(i int, to, action, dir, from, comment string) {
		t.Helper()
		r := rules[i]
		if r.To != to || r.Action != action || r.Direction != dir || r.From != from || r.Comment != comment {
			t.Errorf("rule %d = %+v", i, r)
		}
	}
	check(0, "22/tcp", "ALLOW", "", "Anywhere", "")
	check(1, "80,443/tcp", "ALLOW", "", "203.0.113.0/24", "web office")
	check(2, "25", "DENY", "OUT", "Anywhere", "")
	check(4, "OpenSSH", "LIMIT", "", "Anywhere", "")
	check(5, "10.0.0.2 6000/udp", "ALLOW", "", "10.0.0.1 5000", "")
	if got := rules[1].DeleteSpec(); strings.Join(got, " ") != "allow from 203.0.113.0/24 to any port 80,443 proto tcp" {
		t.Errorf("DeleteSpec = %q", got)
	}
	if ParseAdded("Added user rules (see 'ufw status' for running firewall):\n(None)\n") != nil {
		t.Error("(None) should give no rules")
	}
}

func TestSplitArgs(t *testing.T) {
	got := splitArgs(`allow 22 comment 'a b' x "c d"`)
	want := []string{"allow", "22", "comment", "a b", "x", "c d"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestNewRuleValidateAndArgs(t *testing.T) {
	ok := []struct {
		r    NewRule
		args string
	}{
		{NewRule{Action: "allow", Port: "22", Proto: "tcp"}, "allow in proto tcp from any to any port 22"},
		{NewRule{Action: "allow", Port: "80,443", Proto: "tcp", From: "203.0.113.0/24", Comment: "web"},
			"allow in proto tcp from 203.0.113.0/24 to any port 80,443 comment web"},
		{NewRule{Action: "deny", Direction: "out", Port: "25"}, "deny out from any to any port 25"},
		{NewRule{Action: "limit", Port: "22", Proto: "tcp", Position: 1}, "insert 1 limit in proto tcp from any to any port 22"},
		{NewRule{Action: "allow", From: "2001:db8::1"}, "allow in from 2001:db8::1 to any"},
		{NewRule{Action: "allow", Port: "6000:6007", Proto: "udp"}, "allow in proto udp from any to any port 6000:6007"},
	}
	for _, c := range ok {
		if err := c.r.Validate(); err != nil {
			t.Errorf("%+v: %v", c.r, err)
			continue
		}
		if got := strings.Join(c.r.Args(), " "); got != c.args {
			t.Errorf("Args = %q, want %q", got, c.args)
		}
	}
	bad := []struct {
		r   NewRule
		err error
	}{
		{NewRule{Action: "open"}, ErrAction},
		{NewRule{Action: "allow", Direction: "fwd"}, ErrDirection},
		{NewRule{Action: "allow", Proto: "icmp"}, ErrProto},
		{NewRule{Action: "allow", Port: "0"}, ErrPort},
		{NewRule{Action: "allow", Port: "70000"}, ErrPort},
		{NewRule{Action: "allow", Port: "22;rm"}, ErrPort},
		{NewRule{Action: "allow", Port: "100:50", Proto: "tcp"}, ErrPort},
		{NewRule{Action: "allow", Port: "80,443"}, ErrPortProto},
		{NewRule{Action: "allow", Port: "1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16", Proto: "tcp"}, ErrPort},
		{NewRule{Action: "allow", From: "1.2.3.4/99"}, ErrAddress},
		{NewRule{Action: "allow", From: "-rf"}, ErrAddress},
		{NewRule{Action: "allow", From: "fe80::1%eth0"}, ErrAddress},
		{NewRule{Action: "allow", From: "1.2.3.4", To: "::1"}, ErrFamily},
		{NewRule{Action: "allow", Comment: "it's"}, ErrComment},
		{NewRule{Action: "allow", Comment: "a\x1b[31m"}, ErrComment},
		{NewRule{Action: "allow", Comment: strings.Repeat("x", MaxCommentLen+1)}, ErrComment},
		{NewRule{Action: "limit", Direction: "out"}, ErrLimitInOnly},
		{NewRule{Action: "allow", Position: -1}, ErrPosition},
	}
	for _, c := range bad {
		if err := c.r.Validate(); !errors.Is(err, c.err) {
			t.Errorf("%+v: got %v, want %v", c.r, err, c.err)
		}
	}
}

func ctxFor(client string, ports ...int) SSHContext {
	c := SSHContext{Ports: ports}
	if client != "" {
		c.Client = netip.MustParseAddr(client)
	}
	return c
}

func TestSSHReachable(t *testing.T) {
	deny := Policy{Incoming: "deny"}
	rules := ParseNumbered(numbered)
	c := ctxFor("198.51.100.7", 22)
	if !SSHReachable(rules, deny, c) {
		t.Fatal("rule 1 allows 22/tcp")
	}
	// without rule 1, OpenSSH LIMIT still allows 22
	if !SSHReachable(Without(rules, 0), deny, c) {
		t.Fatal("OpenSSH profile should cover 22")
	}
	// without 1 and 5: blocked
	if SSHReachable(Without(rules, 0, 4), deny, c) {
		t.Fatal("no rule left for 22")
	}
	// default allow keeps it reachable
	if !SSHReachable(nil, Policy{Incoming: "allow"}, c) {
		t.Fatal("default allow")
	}
	// a DENY before the ALLOW wins (first match)
	denyFirst := With(rules, Rule{To: "22/tcp", Action: "DENY", Direction: "IN", From: "Anywhere"}, 1)
	if SSHReachable(denyFirst, deny, c) {
		t.Fatal("first matching rule is DENY")
	}
	// source-restricted allow: only when the client is inside
	office := []Rule{{To: "22", Action: "ALLOW", Direction: "IN", From: "198.51.100.0/24"}}
	if !SSHReachable(office, deny, c) {
		t.Fatal("client inside allowed prefix")
	}
	if SSHReachable(office, deny, ctxFor("203.0.113.1", 22)) {
		t.Fatal("client outside allowed prefix")
	}
	if SSHReachable(office, deny, ctxFor("", 22)) {
		t.Fatal("unknown client must not count restricted rules")
	}
	// custom port
	if SSHReachable(rules[:1], deny, ctxFor("198.51.100.7", 2222)) {
		t.Fatal("22/tcp does not cover 2222")
	}
	// ranges, lists, udp
	cases := map[string]bool{"2000:3000/tcp": true, "80,2222": true, "2222/udp": false, "Nginx Full": false, "Anywhere": true, "10.0.0.1": true}
	for to, want := range cases {
		r := []Rule{{To: to, Action: "ALLOW", Direction: "IN", From: "Anywhere"}}
		if got := SSHReachable(r, deny, ctxFor("", 2222)); got != want {
			t.Errorf("To=%q: got %v, want %v", to, got, want)
		}
	}
	// IPv6 client uses the (v6) lines
	if !SSHReachable(rules, deny, ctxFor("2001:db8::5", 22)) {
		t.Fatal("v6 rule 6 allows 22")
	}
	if SSHReachable(Without(rules, 5), deny, ctxFor("2001:db8::5", 22)) {
		t.Fatal("no v6 rule left")
	}
}

func TestDetectSSH(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c := DetectSSH(env(map[string]string{"SSH_CONNECTION": "198.51.100.7 51000 10.0.0.2 2222"}), nil)
	if !c.Detected || c.Ports[0] != 2222 || c.Client.String() != "198.51.100.7" {
		t.Fatalf("got %+v", c)
	}
	c = DetectSSH(env(nil), func() string { return "port 22\nport 2200\naddressfamily any\n" })
	if !reflect.DeepEqual(c.Ports, []int{22, 2200}) || c.Client.IsValid() {
		t.Fatalf("got %+v", c)
	}
	c = DetectSSH(env(nil), func() string { return "" })
	if c.Detected || !reflect.DeepEqual(c.Ports, []int{22}) {
		t.Fatalf("got %+v", c)
	}
}

func TestTwin(t *testing.T) {
	rules := ParseNumbered(numbered)
	if got := Twin(rules, 0); got != 5 {
		t.Fatalf("Twin(0) = %d, want 5", got)
	}
	if got := Twin(rules, 5); got != 0 {
		t.Fatalf("Twin(5) = %d, want 0", got)
	}
	if got := Twin(rules, 1); got != -1 {
		t.Fatalf("Twin(1) = %d, want -1", got)
	}
}

func TestParseDockerPS(t *testing.T) {
	out := "npm\t\n" +
		"app\t127.0.0.1:8080->80/tcp\n" +
		"db\t0.0.0.0:5432->5432/tcp, [::]:5432->5432/tcp\n" +
		"web\t80/tcp, 203.0.113.5:8443->443/tcp\n" +
		"old\t:::9000->9000/tcp, [::1]:9001->9001/tcp\n"
	got := ParseDockerPS(out)
	want := []PublishedPort{
		{Container: "db", HostIP: "0.0.0.0", HostPort: "5432", Target: "5432/tcp"},
		{Container: "db", HostIP: "::", HostPort: "5432", Target: "5432/tcp"},
		{Container: "web", HostIP: "203.0.113.5", HostPort: "8443", Target: "443/tcp"},
		{Container: "old", HostIP: "::", HostPort: "9000", Target: "9000/tcp"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

// fakeRun records calls and answers from a table keyed by the joined args.
type fakeRun struct {
	calls   []string
	answers map[string]string
	fail    map[string]string
}

func (f *fakeRun) run(_ context.Context, name string, args ...string) ([]byte, []byte, error) {
	key := strings.Join(args, " ")
	f.calls = append(f.calls, key)
	if msg, ok := f.fail[key]; ok {
		return nil, []byte(msg), errors.New("exit status 1")
	}
	return []byte(f.answers[key]), nil, nil
}

func TestClientCommands(t *testing.T) {
	f := &fakeRun{answers: map[string]string{
		"status verbose":  verboseActive,
		"status numbered": numbered,
	}, fail: map[string]string{
		"--force delete 99": "ERROR: Could not find rule '99'\n",
	}}
	c := &Client{Run: f.run, UFW: "/usr/sbin/ufw"}
	ctx := context.Background()
	st, err := c.Status(ctx)
	if err != nil || len(st.Rules) != 9 {
		t.Fatalf("Status: %v %d", err, len(st.Rules))
	}
	if _, err := c.Add(ctx, NewRule{Action: "allow", Port: "22", Proto: "tcp"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Add(ctx, NewRule{Action: "allow", Port: "x"}); !errors.Is(err, ErrPort) {
		t.Fatalf("invalid rule must not run: %v", err)
	}
	if _, err := c.Delete(ctx, Rule{Num: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Delete(ctx, Rule{Spec: []string{"allow", "22", "comment", "x"}}); err != nil {
		t.Fatal(err)
	}
	_, err = c.Delete(ctx, Rule{Num: 99})
	var ue *Error
	if !errors.As(err, &ue) || ue.Msg != "Could not find rule '99'" {
		t.Fatalf("error = %v", err)
	}
	c.Enable(ctx)
	c.Disable(ctx)
	c.Reload(ctx)
	want := []string{
		"status verbose", "status numbered",
		"allow in proto tcp from any to any port 22",
		"--force delete 3",
		"--force delete allow 22",
		"--force delete 99",
		"--force enable", "disable", "reload",
	}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls = %q", f.calls)
	}

	// inactive: rules come from `ufw show added`
	f2 := &fakeRun{answers: map[string]string{
		"status verbose": "Status: inactive\n",
		"show added":     "Added user rules (see 'ufw status' for running firewall):\nufw allow 22/tcp\n",
	}}
	c2 := &Client{Run: f2.run, UFW: "ufw"}
	st, err = c2.Status(ctx)
	if err != nil || st.Active || len(st.Rules) != 1 || st.Rules[0].Num != 0 {
		t.Fatalf("inactive status: %+v %v", st, err)
	}

	if _, err := (&Client{}).Status(ctx); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("missing ufw: %v", err)
	}
}

func TestLimitedBuffer(t *testing.T) {
	b := limitedBuffer{max: 4}
	n, _ := b.Write([]byte("abcdef"))
	if n != 6 || b.String() != "abcd" {
		t.Fatalf("n=%d s=%q", n, b.String())
	}
}

func TestSpecFromRule(t *testing.T) {
	rules := ParseNumbered(numbered)
	cases := map[int]string{
		0: "allow in proto tcp from any to any port 22 comment ssh",
		1: "allow in proto tcp from 203.0.113.0/24 to any port 80,443 comment web",
		2: "deny in on eth0 from 203.0.113.9 to any",
		3: "allow out from any to any port 53",
		4: "limit in log from any to any app OpenSSH",
		6: "reject in proto tcp from 10.0.0.0/8 to 10.0.0.5 port 8080",
		7: "deny out log-all proto tcp from any to any port 25 comment smtp",
	}
	for i, want := range cases {
		got, err := SpecFromRule(rules[i])
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("rule %d: %q %v, want %q", i, got, err, want)
		}
	}
	if _, err := SpecFromRule(rules[8]); !errors.Is(err, ErrRoute) {
		t.Errorf("route rule: %v", err)
	}
	r := Rule{To: "Nginx Full", Action: "ALLOW", Direction: "IN", From: "Anywhere"}
	if got, _ := SpecFromRule(r); strings.Join(got, "|") != "allow|in|from|any|to|any|app|Nginx Full" {
		t.Errorf("app with space: %q", got)
	}
	r = Rule{To: "Anywhere/udp", Action: "ALLOW", Direction: "IN", From: "Anywhere/udp"}
	if got, _ := SpecFromRule(r); strings.Join(got, " ") != "allow in proto udp from any to any" {
		t.Errorf("proto only: %q", got)
	}
	added := ParseAdded("ufw allow 22/tcp comment 'x'\n")[0]
	if got, _ := SpecFromRule(added); strings.Join(got, " ") != "allow 22/tcp comment x" {
		t.Errorf("inactive spec: %q", got)
	}
	bad := Rule{To: "22/tcp", Action: "ALLOW", Direction: "IN", From: "Anywhere", Comment: "it's"}
	if _, err := SpecFromRule(bad); err == nil {
		t.Error("quote in comment must be refused")
	}
}

func TestValidSpec(t *testing.T) {
	for _, s := range [][]string{
		nil, {"open", "22"}, {"allow", "--force"}, {"allow", "22;rm"[:2], "$(x)"}, {"allow", "a\x1b"}, {"route"},
	} {
		if ValidSpec(s) == nil {
			t.Errorf("%q accepted", s)
		}
	}
	if ValidSpec([]string{"route", "allow", "in", "on", "eth0"}) != nil || ValidSpec([]string{"allow", "22", "comment", "a b"}) != nil {
		t.Error("valid specs refused")
	}
}

func TestVerifyAndAddSpec(t *testing.T) {
	f := &fakeRun{answers: map[string]string{
		"--dry-run allow 22": "Skipping adding existing rule\nSkipping adding existing rule (v6)\n",
		"--dry-run allow 23": "Rule added\n",
		"insert 9 allow 22":  "",
		"insert 2 allow 22":  "Rule inserted\n",
		"allow 22":           "Rule added\n",
	}, fail: map[string]string{"insert 9 allow 22": "ERROR: Invalid position '9'\n"}}
	c := &Client{Run: f.run, UFW: "ufw"}
	ctx := context.Background()
	if err := c.Verify(ctx, []string{"allow", "22"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Verify(ctx, []string{"allow", "23"}); !errors.Is(err, ErrNotSame) {
		t.Fatalf("missing rule: %v", err)
	}
	if out, err := c.AddSpec(ctx, []string{"allow", "22"}, 2); err != nil || out != "Rule inserted" {
		t.Fatal(out, err)
	}
	if out, err := c.AddSpec(ctx, []string{"allow", "22"}, 9); err != nil || out != "Rule added" {
		t.Fatalf("invalid position falls back to append: %q %v", out, err)
	}
	if _, err := c.AddSpec(ctx, []string{"--force", "reset"}, 0); err == nil {
		t.Fatal("unsafe spec ran")
	}
	if _, err := c.SetLogging(ctx, "verbose; rm"); err == nil {
		t.Fatal("bad level")
	}
}

func TestParseLog(t *testing.T) {
	text := "Dec 17 10:00:00 vps kernel: [ 12.345] [UFW BLOCK] IN=eth0 OUT= MAC=aa SRC=203.0.113.9 DST=10.0.0.2 LEN=60 PROTO=TCP SPT=5000 DPT=3306 WINDOW=1 SYN\n" +
		"2026-12-17T10:00:01-0300 vps kernel: [UFW AUDIT INVALID] IN=eth0 OUT= SRC=2001:db8::1 DST=2001:db8::2 PROTO=UDP SPT=53 DPT=53\n" +
		"2026-12-17T10:00:02-0300 vps kernel: something else\n" +
		"2026-12-17T10:00:03-0300 vps kernel: [UFW ALLOW] IN= OUT=eth0 SRC=10.0.0.2 DST=1.1.1.1 PROTO=ICMP\n"
	es := ParseLog(text, 10)
	if len(es) != 3 {
		t.Fatalf("got %d", len(es))
	}
	if es[0].Action != "ALLOW" || es[0].Out != "eth0" || es[0].Proto != "ICMP" {
		t.Errorf("newest first: %+v", es[0])
	}
	if es[1].Action != "AUDIT INVALID" || es[1].Src != "2001:db8::1" || es[1].Time != "2026-12-17T10:00:01-0300" {
		t.Errorf("%+v", es[1])
	}
	if es[2].Time != "Dec 17 10:00:00" || es[2].DPort != "3306" || es[2].In != "eth0" {
		t.Errorf("syslog format: %+v", es[2])
	}
	if len(ParseLog(text, 1)) != 1 {
		t.Error("limit")
	}
}

func TestLogsReadsFileTail(t *testing.T) {
	dir := t.TempDir()
	orig := LogFile
	t.Cleanup(func() { LogFile = orig })
	LogFile = dir + "/ufw.log"
	line := "Dec 17 10:00:00 vps kernel: [UFW BLOCK] IN=eth0 SRC=1.2.3.4 DST=5.6.7.8 PROTO=TCP DPT=22\n"
	if err := os.WriteFile(LogFile, []byte(strings.Repeat("x", maxLogTail)+"\n"+line), 0o600); err != nil {
		t.Fatal(err)
	}
	es, src, err := (&Client{}).Logs(context.Background())
	if err != nil || src != SourceFile || len(es) != 1 || es[0].Src != "1.2.3.4" {
		t.Fatalf("%v %q %v", es, src, err)
	}
	link := dir + "/link.log"
	if err := os.Symlink(LogFile, link); err == nil {
		LogFile = link
		if _, _, err := (&Client{}).Logs(context.Background()); err == nil {
			t.Error("symlinked log must not be followed")
		}
	}
}
