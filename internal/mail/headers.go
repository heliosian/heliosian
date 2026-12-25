package mail

import (
	"bytes"
	netmail "net/mail"
	"regexp"
	"strconv"
	"strings"
)

type HeaderLine string

func (h HeaderLine) Name() string {
	line, _, _ := strings.Cut(string(h), "\r\n")
	name, _, _ := strings.Cut(line, ":")
	return strings.ToLower(strings.TrimSpace(name))
}

func (h HeaderLine) Value() string {
	_, rest, _ := strings.Cut(string(h), ":")
	rest = strings.ReplaceAll(rest, "\r\n\t", " ")
	rest = strings.ReplaceAll(rest, "\r\n ", " ")
	return strings.TrimSpace(rest)
}

func nextLine(rest []byte) ([]byte, []byte) {
	i := bytes.IndexAny(rest, "\r\n")
	if i < 0 {
		return rest, nil
	}
	line := rest[:i]
	if rest[i] == '\r' && i+1 < len(rest) && rest[i+1] == '\n' {
		return line, rest[i+2:]
	}
	return line, rest[i+1:]
}

func SplitMessage(raw []byte) ([]HeaderLine, []byte) {
	lines := []HeaderLine{}
	var header strings.Builder
	end := func() {
		if header.Len() > 0 {
			lines = append(lines, HeaderLine(header.String()))
			header.Reset()
		}
	}
	rest := raw
	for len(rest) > 0 {
		var line []byte
		line, rest = nextLine(rest)
		if len(line) == 0 {
			break
		}
		if (line[0] == ' ' || line[0] == '\t') && header.Len() > 0 {
			header.WriteString("\r\n")
		} else {
			end()
		}
		header.Write(line)
	}
	end()
	return lines, rest
}

func Header(lines []HeaderLine, name string) string {
	for _, l := range lines {
		if l.Name() == name {
			return l.Value()
		}
	}
	return ""
}

func AddressOf(from string) string {
	if a, err := netmail.ParseAddress(from); err == nil {
		return a.Address
	}
	return strings.Trim(strings.TrimSpace(from), "<>")
}

func IsAddress(address string) bool {
	return AddressOf(address) == address && strings.Contains(address, "@")
}

func Normalize(address string) string {
	return strings.ToLower(strings.TrimSpace(address))
}

func NormalizeAll(addresses []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, a := range addresses {
		a = Normalize(a)
		if a == "" || !strings.Contains(a, "@") || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}

func Authenticated(lines []HeaderLine) string {
	results, ok := mailgunResults(lines)
	if !ok {
		return "no authentication results from Mailgun"
	}
	_, from, _ := strings.Cut(strings.ToLower(AddressOf(Header(lines, "from"))), "@")
	passed, arc := passes(results, from)
	if passed {
		return ""
	}
	if arc {
		if forwarded, _ := passes(sealedResults(lines), from); forwarded {
			return ""
		}
	}
	return "the sender's address passed neither SPF nor DKIM"
}

func mailgunResults(lines []HeaderLine) (string, bool) {
	value := Header(lines, "authentication-results")
	id, _, _ := strings.Cut(uncommented(value), ";")
	before, spf := trusted(value)
	_, results, _ := strings.Cut(before+spf, ";")
	return results, strings.HasSuffix(strings.ToLower(strings.TrimSpace(id)), ".mailgun.org")
}

func SealedSender(lines []HeaderLine) string {
	results, ok := mailgunResults(lines)
	if !ok {
		return ""
	}
	if _, arc := passes(results, ""); !arc {
		return ""
	}
	for _, result := range strings.Split(sealedResults(lines), ";") {
		fields := strings.Fields(strings.ToLower(result))
		if len(fields) == 0 || fields[0] != "spf=pass" {
			continue
		}
		for _, field := range fields[1:] {
			if address, ok := strings.CutPrefix(field, "smtp.mailfrom="); ok {
				return strings.Trim(address, `"`)
			}
		}
	}
	return ""
}

func passes(results, from string) (passed, arc bool) {
	for _, result := range strings.Split(results, ";") {
		fields := strings.Fields(strings.ToLower(result))
		if len(fields) == 0 {
			continue
		}
		props := map[string]string{}
		for _, field := range fields[1:] {
			name, value, _ := strings.Cut(field, "=")
			value = strings.Trim(value, `"`)
			if _, domain, ok := strings.Cut(value, "@"); ok {
				value = domain
			}
			if _, repeated := props[name]; !repeated {
				props[name] = value
			}
		}
		switch {
		case fields[0] == "arc=pass":
			arc = true
		case fields[0] == "dmarc=pass" && aligned(props["header.from"], from):
			passed = true
		case fields[0] == "dkim=pass" && aligned(props["header.d"], from):
			passed = true
		case fields[0] == "spf=pass" && aligned(props["smtp.mailfrom"], from):
			passed = true
		}
	}
	return passed, arc
}

func sealedResults(lines []HeaderLine) string {
	newest, sealer := 0, ""
	for _, l := range lines {
		if l.Name() != "arc-seal" {
			continue
		}
		tags := arcTags(l.Value())
		if i, _ := strconv.Atoi(tags["i"]); i > newest {
			newest, sealer = i, tags["d"]
		}
	}
	if sealer != "google.com" {
		return ""
	}
	for _, l := range lines {
		if l.Name() != "arc-authentication-results" {
			continue
		}
		instance, _, _ := strings.Cut(uncommented(l.Value()), ";")
		if arcTags(instance)["i"] != strconv.Itoa(newest) {
			continue
		}
		// Google repeats an identity the sender chose in its dkim results, then writes one spf result, and passes reads
		// none of the dkim ones. A second spf result is the sender's, whichever it is.
		if len(spfStart.FindAllStringIndex(l.Value(), 2)) > 1 {
			return ""
		}
		before, spf := trusted(l.Value())
		if spf != "" {
			return spf
		}
		_, rest, _ := strings.Cut(before, ";")
		_, results, _ := strings.Cut(rest, ";")
		return results
	}
	return ""
}

func arcTags(value string) map[string]string {
	tags := map[string]string{}
	for _, tag := range strings.Split(value, ";") {
		name, v, _ := strings.Cut(tag, "=")
		tags[strings.ToLower(strings.TrimSpace(name))] = strings.ToLower(strings.TrimSpace(v))
	}
	return tags
}

func aligned(domain, from string) bool {
	if domain == "" || from == "" {
		return false
	}
	return domain == from || strings.HasSuffix(from, "."+domain) || strings.HasSuffix(domain, "."+from)
}

// The sender chooses the address and greeting the spf results repeat, after the dkim results and before any dmarc one. Every
// quote, comment and semicolon there has to be the service's own, or the sender could have written results into it.
const (
	plainWord  = "[!#-'*-:<-?A-~]+"
	plainNotes = `(\s+\([^()";]*\))?`
)

var (
	spfStart   = regexp.MustCompile(`(?i);\s*spf=`)
	dmarcStart = regexp.MustCompile(`(?i);\s*dmarc=`)
	spfResults = regexp.MustCompile(`(?i)^;\s*spf=\w+` + plainNotes + `\s+smtp\.mailfrom=` + quotedOrNot(plainWord+"@"+plainWord) +
		`(\s*;\s*spf=\w+` + plainNotes + `\s+smtp\.helo=` + quotedOrNot(plainWord) + `)?\s*$`)
)

func quotedOrNot(value string) string {
	return `("` + value + `"|` + value + `)`
}

// trusted answers a results header in two pieces, up to the spf results and from them on, both blank when the sender may
// have written in it. Its callers read the pieces as they are: looking for spf again could find what was never checked.
func trusted(value string) (before, spf string) {
	start := spfStart.FindStringIndex(value)
	if start == nil {
		return uncommented(value), ""
	}
	before, spf = value[:start[0]], value[start[0]:]
	chosen := spf
	if dmarc := dmarcStart.FindAllStringIndex(value, -1); len(dmarc) > 0 {
		end := dmarc[len(dmarc)-1][0]
		if end < start[0] {
			return "", ""
		}
		chosen = value[start[0]:end]
	}
	if !spfResults.MatchString(chosen) {
		return "", ""
	}
	return uncommented(before), uncommented(spf)
}

func uncommented(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case depth == 0:
			b.WriteRune(r)
		}
	}
	return b.String()
}
