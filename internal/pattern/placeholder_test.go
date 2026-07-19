package pattern

import "testing"

func TestPlaceholders(t *testing.T) {
	p := Pattern{Command: "kubectl logs -n {{namespace:default}} {{pod}} --tail {{lines:100}}"}
	phs := p.Placeholders()
	if len(phs) != 3 {
		t.Fatalf("expected 3 placeholders, got %d: %+v", len(phs), phs)
	}
	if phs[0].Name != "namespace" || phs[0].Default != "default" {
		t.Errorf("bad first placeholder: %+v", phs[0])
	}
	if phs[1].Name != "pod" || phs[1].Default != "" {
		t.Errorf("bad second placeholder: %+v", phs[1])
	}
	if phs[2].Name != "lines" || phs[2].Default != "100" {
		t.Errorf("bad third placeholder: %+v", phs[2])
	}
}

func TestPlaceholdersDedup(t *testing.T) {
	p := Pattern{Command: "scp {{host}}:{{path}} ./ && ssh {{host:web1}}"}
	phs := p.Placeholders()
	if len(phs) != 2 {
		t.Fatalf("expected 2 unique placeholders, got %d", len(phs))
	}
	// Repeated name picks up the later non-empty default.
	if phs[0].Name != "host" || phs[0].Default != "web1" {
		t.Errorf("dedup default not applied: %+v", phs[0])
	}
}

func TestPlaceholdersExcludeEnvironmentExpressions(t *testing.T) {
	p := Pattern{Command: `ssh {{.env("USER")}}@{{server}}`}
	phs := p.Placeholders()
	if len(phs) != 1 || phs[0].Name != "server" {
		t.Fatalf("environment expression should not become a fill field: %+v", phs)
	}
}

func TestPlaceholderDefaultExpandsEnvironmentExpression(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	p := Pattern{Command: `ssh {{username:.env("HTF_TEST_USER")}}@{{server:localhost}}`}
	phs := p.Placeholders()
	if len(phs) != 2 {
		t.Fatalf("expected 2 placeholders, got %d: %+v", len(phs), phs)
	}
	if phs[0].Name != "username" || phs[0].Default != "alice" {
		t.Errorf("environment-backed default = %+v, want username/alice", phs[0])
	}
	if phs[1].Name != "server" || phs[1].Default != "localhost" {
		t.Errorf("literal default = %+v, want server/localhost", phs[1])
	}
}

func TestNoPlaceholders(t *testing.T) {
	p := Pattern{Command: "echo '{{not valid syntax'"}
	if p.HasPlaceholders() {
		t.Errorf("unclosed braces should not count as placeholders")
	}
	if got := p.Placeholders(); got != nil {
		t.Errorf("expected nil, got %+v", got)
	}
}

func TestFill(t *testing.T) {
	cmd := "kubectl logs -n {{namespace:default}} {{pod}}"
	got := Fill(cmd, map[string]string{"pod": "api-abc123", "namespace": "prod"})
	want := "kubectl logs -n prod api-abc123"
	if got != want {
		t.Errorf("Fill = %q, want %q", got, want)
	}

	// Missing value falls back to declared default.
	got = Fill(cmd, map[string]string{"pod": "api-abc123"})
	want = "kubectl logs -n default api-abc123"
	if got != want {
		t.Errorf("Fill with default = %q, want %q", got, want)
	}
}

func TestFillRepeatedName(t *testing.T) {
	got := Fill("ssh {{host}} 'hostname' && scp f {{host}}:/tmp/", map[string]string{"host": "web1"})
	want := "ssh web1 'hostname' && scp f web1:/tmp/"
	if got != want {
		t.Errorf("Fill = %q, want %q", got, want)
	}
}

func TestFillRepeatedNameUsesCanonicalDefault(t *testing.T) {
	command := "ssh {{host}} 'hostname' && scp f {{host:web1}}:/tmp/"
	want := "ssh web1 'hostname' && scp f web1:/tmp/"
	if got := Fill(command, nil); got != want {
		t.Errorf("Fill = %q, want %q", got, want)
	}
	if got := FillPreview(command, nil); got != want {
		t.Errorf("FillPreview = %q, want %q", got, want)
	}
}

func TestFillPreviewShowsMissing(t *testing.T) {
	got := FillPreview("mv {{src}} {{dst}}", map[string]string{"src": "a.txt"})
	want := "mv a.txt ⟨dst⟩"
	if got != want {
		t.Errorf("FillPreview = %q, want %q", got, want)
	}
}

func TestFillExpandsEnvironmentVariables(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	command := `ssh {{ .env("HTF_TEST_USER") }}@{{server}}`
	want := "ssh alice@example.com"

	if got := Fill(command, map[string]string{"server": "example.com"}); got != want {
		t.Errorf("Fill = %q, want %q", got, want)
	}
	if got := FillPreview(command, map[string]string{"server": "example.com"}); got != want {
		t.Errorf("FillPreview = %q, want %q", got, want)
	}
}

func TestFillUsesAndOverridesEnvironmentBackedDefault(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	command := `ssh {{username:.env("HTF_TEST_USER")}}@{{server:localhost}}`

	if got := Fill(command, nil); got != "ssh alice@localhost" {
		t.Errorf("Fill with environment default = %q", got)
	}
	values := map[string]string{"username": "bob", "server": "example.com"}
	if got := Fill(command, values); got != "ssh bob@example.com" {
		t.Errorf("Fill with overrides = %q", got)
	}
}

func TestFillExpandsEnvironmentWithinComposedDefault(t *testing.T) {
	t.Setenv("HTF_TEST_USER", "alice")
	command := `echo {{home:/Users/.env("HTF_TEST_USER")/src}}`
	if got := Fill(command, nil); got != "echo /Users/alice/src" {
		t.Errorf("Fill with composed default = %q", got)
	}
}

func TestFillExpandsUndefinedEnvironmentVariableToEmpty(t *testing.T) {
	const variable = "HTF_TEST_VARIABLE_THAT_IS_NOT_SET"
	t.Setenv(variable, "")
	if got := Fill(`echo {{.env("`+variable+`")}}`, nil); got != "echo " {
		t.Errorf("Fill = %q, want an empty environment value", got)
	}
}

func TestResolveValuesCapturesEffectiveDefaults(t *testing.T) {
	t.Setenv("HTF_RESOLVED_USER", "alice")
	p := Pattern{Command: `ssh {{user:.env("HTF_RESOLVED_USER")}}@{{host:localhost}} {{path}}`}
	resolved := p.ResolveValues(map[string]string{"host": "example.com"})
	if resolved["user"] != "alice" || resolved["host"] != "example.com" || resolved["path"] != "" {
		t.Fatalf("ResolveValues = %v", resolved)
	}
	resolved["host"] = "mutated"
	if got := p.ResolveValues(nil)["host"]; got != "localhost" {
		t.Fatalf("ResolveValues retained caller mutation: %q", got)
	}
}
