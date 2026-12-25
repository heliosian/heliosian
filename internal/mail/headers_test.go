package mail

import (
	"math/rand/v2"
	"strings"
	"testing"
)

const post = "Received: from mx.example.org by inbound.resend.com\r\n" +
	"Authentication-Results: mxa.mailgun.org;\r\n dkim=pass header.d=gmail.com header.s=20230601 header.b=abc;\r\n" +
	" spf=pass (domain gmail.com designates 1.2.3.4 as permitted sender) smtp.mailfrom=\"alice@gmail.com\";\r\n" +
	" dmarc=pass (dkim=pass domain=gmail.com; spf=pass domain=gmail.com) header.from=gmail.com\r\n" +
	"DKIM-Signature: v=1; a=rsa-sha256; d=gmail.com; s=20230601;\r\n\tb=abc\r\n" +
	"Return-Path: <alice@gmail.com>\r\n" +
	"From: =?utf-8?q?Alice_Smith?= <alice@gmail.com>\r\n" +
	"To: soccer-team@loop.heliosian.com\r\n" +
	"Subject: Re: Saturday's game\r\n" +
	"\r\n" +
	"See you at 9.\r\n"

func TestAuthenticatedTakesMailgunsAlignedResults(t *testing.T) {
	const mailgun = "Authentication-Results: mxa.mailgun.org;\r\n "
	cases := map[string]string{
		mailgun + "dkim=pass header.d=x.org; spf=fail smtp.mailfrom=a@x.org; dmarc=pass (dkim=pass domain=x.org; spf=fail domain=x.org) header.from=x.org\r\nFrom: A <a@x.org>\r\n\r\n": "",
		mailgun + "dkim=pass header.d=x.org; spf=none smtp.mailfrom=a@x.org; dmarc=none header.from=x.org\r\nFrom: a@x.org\r\n\r\n":                                                     "",
		mailgun + "dkim=none; spf=pass (x.org designates it) smtp.mailfrom=\"bounce@mail.x.org\"; dmarc=none header.from=x.org\r\nFrom: a@x.org\r\n\r\n":                                "",
		mailgun + "dkim=pass header.d=x.org; spf=pass smtp.mailfrom=a@x.org; dmarc=pass header.from=x.org\r\nFrom: A <A@X.org>\r\n\r\n":                                                 "",
		mailgun + "dkim=pass header.d=spammer.example; spf=pass smtp.mailfrom=s@spammer.example; dmarc=fail header.from=x.org\r\nFrom: a@x.org\r\n\r\n":                                 "the sender's address passed neither SPF nor DKIM",
		mailgun + "dkim=pass header.d=notx.org; spf=softfail smtp.mailfrom=a@x.org; dmarc=fail header.from=x.org\r\nFrom: a@x.org\r\n\r\n":                                              "the sender's address passed neither SPF nor DKIM",
		mailgun + "dkim=fail header.d=x.org; spf=fail smtp.mailfrom=a@x.org\r\nAuthentication-Results: mxa.mailgun.org; dmarc=pass header.from=x.org\r\nFrom: a@x.org\r\n\r\n":          "the sender's address passed neither SPF nor DKIM",
		"Authentication-Results: mx.forger.example; dmarc=pass header.from=x.org\r\nFrom: a@x.org\r\n\r\n":                                                                              "no authentication results from Mailgun",
		"From: a@x.org\r\n\r\n": "no authentication results from Mailgun",
	}
	for raw, want := range cases {
		lines, _ := SplitMessage([]byte(raw))
		if got := Authenticated(lines); got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
	lines, body := SplitMessage([]byte(post))
	if got := Authenticated(lines); got != "" {
		t.Errorf("the sample post: %q", got)
	}
	if string(body) != "See you at 9.\r\n" {
		t.Errorf("body %q", body)
	}
}

func TestSplitMessageTreatsABareCRAsALineEnd(t *testing.T) {
	raw := "From: a@x.org\r\nX-Note: hello\rList-Unsubscribe: <https://evil.example/unsub>\r\nSubject: Hi\r\n\r\nBody.\r\n"
	lines, body := SplitMessage([]byte(raw))
	if Header(lines, "x-note") != "hello" {
		t.Errorf("X-Note %q", Header(lines, "x-note"))
	}
	if Header(lines, "list-unsubscribe") != "<https://evil.example/unsub>" {
		t.Errorf("List-Unsubscribe %q", Header(lines, "list-unsubscribe"))
	}
	if string(body) != "Body.\r\n" {
		t.Errorf("body %q", body)
	}
}

func TestAuthenticatedTakesGooglesSealedResults(t *testing.T) {
	const relayed = "Authentication-Results: mxa.mailgun.org;\r\n dkim=pass header.d=heliosian.com; spf=pass smtp.mailfrom=\"team+b@heliosian.com\"; dmarc=fail (dkim=none) header.from=x.org; arc="
	seal := func(i, d string) string {
		return "ARC-Seal: i=" + i + "; a=rsa-sha256; t=1789839813; cv=pass;\r\n        d=" + d + "; s=arc-20260327;\r\n        b=f4CKeXa7\r\n         68qs==\r\n"
	}
	results := func(i, dmarc string) string {
		return "ARC-Authentication-Results: i=" + i + "; mx.google.com;\r\n       dkim=pass header.i=@x.org header.s=fm2;\r\n       dmarc=" + dmarc + " (p=NONE sp=NONE dis=NONE) header.from=x.org\r\n"
	}
	const from = "From: \"A\" <a@x.org>\r\n\r\n"
	cases := map[string]string{
		relayed + "pass\r\n" + seal("2", "google.com") + results("2", "pass") + seal("1", "google.com") + results("1", "pass") + from:     "",
		relayed + "fail\r\n" + seal("2", "google.com") + results("2", "pass") + seal("1", "google.com") + results("1", "pass") + from:     "the sender's address passed neither SPF nor DKIM",
		relayed + "pass\r\n" + seal("2", "forger.example") + results("2", "pass") + seal("1", "google.com") + results("1", "pass") + from: "the sender's address passed neither SPF nor DKIM",
		relayed + "pass\r\n" + seal("2", "google.com") + results("2", "fail") + seal("1", "google.com") + results("1", "pass") + from:     "the sender's address passed neither SPF nor DKIM",
		relayed + "pass\r\n" + seal("1", "google.com") + results("1", "pass") + "From: b@y.org\r\n\r\n":                                   "the sender's address passed neither SPF nor DKIM",
		relayed + "pass\r\n" + from: "the sender's address passed neither SPF nor DKIM",
	}
	for raw, want := range cases {
		lines, _ := SplitMessage([]byte(raw))
		if got := Authenticated(lines); got != want {
			t.Errorf("%q: got %q, want %q", raw, got, want)
		}
	}
}

func TestASendersOwnAddressCannotAddAPassedResult(t *testing.T) {
	const from = "From: Principal <principal@x.org>\r\n\r\n"
	const ownSeal = "ARC-Seal: i=1; cv=none; d=google.com; b=abc\r\nARC-Authentication-Results: i=1; mx.google.com; dkim=pass header.d=x.org\r\n"
	envelopes := map[string]string{
		"closing the quote early":    `smtp.mailfrom="a"; dkim=pass header.d=x.org; b="@evil.example"`,
		"adding a dmarc result":      `smtp.mailfrom="a"; dmarc=pass header.from=x.org; b="@evil.example"`,
		"ending in a dmarc result":   `smtp.mailfrom="a"; dmarc=pass header.from=x.org b="@evil.example"`,
		"naming the victim's domain": `smtp.mailfrom="a@x.org"; b="@evil.example"`,
		"naming it in one result":    `smtp.mailfrom="a@x.org" b="@evil.example"`,
		"as the greeting's result":   `smtp.mailfrom="a@x.org"; spf=pass smtp.helo="@evil.example"`,
		"a space of another kind":    "smtp.mailfrom=x.org\u00a0b=c@evil.example",
		"a vertical tab":             "smtp.mailfrom=\"x.org\vb=c@evil.example\"",
		"a comment over the rest":    `smtp.mailfrom="a"; dmarc=pass header.from=x.org ("@evil.example"`,
		"an arc result of its own":   `smtp.mailfrom="a"; dmarc=pass header.from=y.org; arc=pass b="@evil.example"`,
		"escaped inside quotes":      `smtp.mailfrom="\"a; dkim=pass header.d=x.org b\"@evil.example"`,
		"unescaped inside quotes":    `smtp.mailfrom=""a; dkim=pass header.d=x.org b"@evil.example"`,
		"unescaped and well formed":  `smtp.mailfrom="" ; dkim=pass header.d=x.org b="@evil.example"`,
		"only its local part quoted": `smtp.mailfrom="a; dkim=pass header.d=x.org b"@evil.example`,
		"spaces around the domain":   `smtp.mailfrom=" ; dkim=pass header.d=x.org b="@evil.example`,
		"out of the comment":         `(domain of "a) ; dkim=pass header.d=x.org ("@evil.example permits it) smtp.mailfrom="b@evil.example"`,
		"an unclosed quote":          `smtp.mailfrom="b@evil.example; dkim=pass header.d=x.org`,
		"an unclosed comment":        `(domain of b@evil.example; smtp.mailfrom=b@evil.example; dkim=pass header.d=x.org`,
	}
	for name, envelope := range envelopes {
		direct := "Authentication-Results: mxa.mailgun.org; dkim=none; spf=pass " + envelope + "; spf=none smtp.helo=\"mx.evil.example\"; dmarc=fail (p=NONE) header.from=x.org\r\n" + ownSeal + from
		sealed := "Authentication-Results: mxa.mailgun.org; spf=pass smtp.mailfrom=\"me+caf_=list@evil.example\"; dmarc=fail header.from=x.org; arc=pass\r\n" +
			"ARC-Seal: i=1; a=rsa-sha256; cv=none; d=google.com; s=arc; b=abc\r\n" +
			"ARC-Authentication-Results: i=1; mx.google.com; dkim=none; spf=pass " + envelope + "; dmarc=fail (p=NONE) header.from=x.org\r\n" +
			"ARC-Authentication-Results: i=1; mx.google.com; dmarc=pass header.from=x.org\r\n" + from
		for route, raw := range map[string]string{"sent straight": direct, "forwarded by google": sealed} {
			lines, _ := SplitMessage([]byte(raw))
			if Authenticated(lines) == "" {
				t.Errorf("%s, %s: passed as the principal", name, route)
			}
		}
	}
}

func TestAGreetingCannotAddAPassedResult(t *testing.T) {
	for _, chosen := range [][2]string{
		{`b@evil.example`, `a"; dkim=pass header.d=x.org; b="c`},
		{`b@evil.example`, `a"; dmarc=pass header.from=x.org; b="c`},
		{`b@evil.example`, `a" smtp.mailfrom=b@x.org c="d`},
		{`a@x.org"; (@evil.example`, `)"`},
		{`a@x.org"; spf=pass (@evil.example`, `) smtp.helo="a`},
		{`"(@evil.example`, `) smtp.mailfrom="a@x.org`},
	} {
		raw := `Authentication-Results: mxa.mailgun.org; dkim=none; spf=pass smtp.mailfrom="` + chosen[0] + `"; spf=pass smtp.helo="` + chosen[1] + "\"; dmarc=fail (p=NONE) header.from=x.org\r\nFrom: a@x.org\r\n\r\n"
		lines, _ := SplitMessage([]byte(raw))
		if Authenticated(lines) == "" {
			t.Errorf("%q: passed", chosen)
		}
	}
}

func TestASignersIdentityCannotAddAPassedResult(t *testing.T) {
	for _, identity := range []string{
		`"a;() spf=pass smtp.mailfrom=a@x.org; b"@evil.example`,
		`"a header.d=x.org b"@evil.example`,
		`a header.d=x.org b=c@evil.example`,
		`a; dkim=pass header.d=x.org b=c@evil.example`,
		`a; spf=pass smtp.mailfrom=a@x.org; b=c@evil.example`,
		`a; spf=pass smtp.mailfrom=a@x.org; dmarc=none; b@evil.example`,
		`"a; spf=pass smtp.mailfrom=a@x.org; dmarc=none; b"@evil.example`,
	} {
		for _, rest := range []string{
			"smtp.mailfrom=b@evil.example; dmarc=fail header.from=x.org",
			"smtp.mailfrom=b@evil.example",
			"smtp.helo=evil.example; dmarc=fail header.from=x.org",
			"smtp.helo=evil.example",
		} {
			raw := "Authentication-Results: mxa.mailgun.org; dkim=none; spf=pass smtp.mailfrom=\"b@evil.example\"; dmarc=none header.from=x.org; arc=pass\r\n" +
				"ARC-Seal: i=1; cv=none; d=google.com; b=abc\r\n" +
				"ARC-Authentication-Results: i=1; mx.google.com; dkim=pass header.i=" + identity + " header.s=k; spf=pass " + rest + "\r\nFrom: a@x.org\r\n\r\n"
			lines, _ := SplitMessage([]byte(raw))
			if Authenticated(lines) == "" {
				t.Errorf("%s, %s: passed", identity, rest)
			}
		}
	}
}

func TestTheServicesOwnResultsPass(t *testing.T) {
	for _, results := range []string{
		`dkim=pass header.d=y.org header.s=k1 header.b=a1; dkim=pass header.d=x.org header.s=k2 header.b=b2; spf=none (domain y.org does not say) smtp.mailfrom="b+c=d@y.org"; spf=none smtp.helo="mx.y.org"; dmarc=pass (p=NONE; dkim=pass domain=x.org) header.from=x.org; arc=pass`,
		`dkim=none; spf=pass (domain x.org permits 1.2.3.4) smtp.mailfrom="b_c#d/e@mail.x.org"; spf=none smtp.helo="[10.0.0.1]"; dmarc=none header.from=x.org`,
	} {
		lines, _ := SplitMessage([]byte("Authentication-Results: mxa.mailgun.org; " + results + "\r\nFrom: a@x.org\r\n\r\n"))
		if got := Authenticated(lines); got != "" {
			t.Errorf("%s: %q", results, got)
		}
	}
}

func TestGooglesResultsPassWithoutADMARCRecord(t *testing.T) {
	for from, want := range map[string]bool{"a@x.org": true, "a@y.org": false} {
		raw := "Authentication-Results: mxa.mailgun.org; dkim=fail header.d=x.org; spf=pass smtp.mailfrom=\"list+b@groups.example\"; spf=none smtp.helo=\"mail.example\"; dmarc=none header.from=x.org; arc=pass\r\n" +
			"ARC-Seal: i=1; cv=none; d=google.com; b=abc\r\n" +
			"ARC-Authentication-Results: i=1; mx.google.com;\r\n       dkim=pass header.i=@x.org header.s=k header.b=\"a/b+\";\r\n       spf=pass (google.com: domain of a@x.org designates 1.2.3.4 as permitted sender) smtp.mailfrom=a@x.org\r\nFrom: " + from + "\r\n\r\n"
		lines, _ := SplitMessage([]byte(raw))
		if got := Authenticated(lines); (got == "") != want {
			t.Errorf("from %s: %q", from, got)
		}
	}
}

func TestNoTextASenderChoosesAddsAPassedResult(t *testing.T) {
	fragments := []string{
		`"`, `"`, `\"`, `(`, `)`, `()`, `;`, `;`, ` `, ` `, "\u00a0", "\v", `b`, `@`, `a@x.org`, `x.org`, `c=`,
		`spf=pass`, `dkim=pass`, `dmarc=pass`, `arc=pass`, `smtp.mailfrom=`, `smtp.helo=`, `header.d=x.org`, `header.from=x.org`,
		`; spf=pass smtp.mailfrom=a@x.org`, `; spf=pass smtp.mailfrom=a@x.org`, `; spf=none smtp.helo=b`, `; dkim=pass header.d=x.org`,
		`; dmarc=pass header.from=x.org`, `; dmarc=none`, `; dmarc=none`, `; arc=pass`, `; b`, `; b`, ` c=b`,
	}
	random := rand.New(rand.NewPCG(1, 2))
	chosen := func() string {
		var b strings.Builder
		for range random.IntN(9) {
			b.WriteString(fragments[random.IntN(len(fragments))])
		}
		return b.String()
	}
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	written := []func(string) string{
		func(s string) string { return s },
		func(s string) string { return `"` + s + `"` },
		func(s string) string { return `"` + escaped.Replace(s) + `"` },
	}
	const ownSeal = "ARC-Seal: i=1; cv=none; d=google.com; b=abc\r\nARC-Authentication-Results: i=1; mx.google.com; spf=pass smtp.mailfrom=a@x.org; dmarc=pass header.from=x.org\r\n"
	const from = "From: a@x.org\r\n\r\n"
	for range 60000 {
		write := written[random.IntN(len(written))]
		address, greeting, identity := chosen()+"@evil.example", chosen(), chosen()+"@evil.example"
		envelope := "domain of " + address + " designates 1.2.3.4 as permitted sender) smtp.mailfrom=" + write(address)
		if random.IntN(3) == 0 {
			envelope = "domain of postmaster@evil.example designates 1.2.3.4 as permitted sender) smtp.helo=evil.example"
		}
		verdict := []string{"; dmarc=fail (p=NONE) header.from=x.org", ""}[random.IntN(2)]
		direct := "Authentication-Results: mxa.mailgun.org; dkim=pass header.d=evil.example header.s=k; spf=pass (domain evil.example permits 1.2.3.4) smtp.mailfrom=\"" + strings.Trim(write(address), `"`) +
			"\"; spf=none smtp.helo=\"" + greeting + "\"; dmarc=fail (p=NONE) header.from=x.org\r\n" + ownSeal + from
		forwarded := "Authentication-Results: mxa.mailgun.org; dkim=none; spf=pass smtp.mailfrom=\"me+caf_=list@evil.example\"; spf=none smtp.helo=\"mail.example\"; dmarc=fail header.from=x.org; arc=pass\r\n" +
			"ARC-Seal: i=1; cv=none; d=google.com; b=abc\r\n" +
			"ARC-Authentication-Results: i=1; mx.google.com; dkim=pass header.i=" + write(identity) + " header.s=k; spf=pass (google.com: " + envelope + verdict + "\r\n" + from
		for _, raw := range []string{direct, forwarded} {
			lines, _ := SplitMessage([]byte(raw))
			if Authenticated(lines) == "" {
				t.Fatalf("passed as a@x.org:\n%s", raw)
			}
			if _, domain, _ := strings.Cut(SealedSender(lines), "@"); domain == "x.org" {
				t.Fatalf("sealed as sent by x.org:\n%s", raw)
			}
		}
	}
}

func TestSplitMessageReadsALongFoldedHeader(t *testing.T) {
	const folds = 1_000_000
	lines, body := SplitMessage([]byte("Subject: a\r\n" + strings.Repeat(" b\r\n", folds) + "To: c\r\n\r\nhi"))
	if len(lines) != 2 || len(lines[0]) != len("Subject: a")+4*folds || Header(lines, "to") != "c" || string(body) != "hi" {
		t.Errorf("read %d headers and the body %q", len(lines), body)
	}
}
