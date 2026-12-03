package ui

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRenderLocalizedTableAndDates(t *testing.T) {
	var out bytes.Buffer
	Render(&out, []any{
		map[string]any{"name": "demo", "created_at": "2026-09-22T12:00:00Z"},
		map[string]any{"name": "worker", "created_at": "2026-09-21T12:00:00Z"},
	}, "snapshot list", "pt")
	got := out.String()
	if !strings.Contains(got, "NOME") || !strings.Contains(got, "CRIADO EM") || !strings.Contains(got, "demo") || strings.Contains(got, "2026-09-22T12:00:00Z") {
		t.Fatalf("unexpected localized table:\n%s", got)
	}
}

func TestRenderSpanishDetail(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"name": "demo", "status": "up", "updated_at": "2026-09-22T12:00:00Z"}, "app info", "es")
	if !strings.Contains(out.String(), "Estado") || !strings.Contains(out.String(), "● activa") || !strings.Contains(out.String(), "Actualizado") {
		t.Fatalf("unexpected Spanish detail:\n%s", out.String())
	}
}

func TestReadMaskedFailsWithoutTTY(t *testing.T) {
	t.Setenv("CI", "1")
	old := os.Stdin
	file, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	os.Stdin = file
	defer func() { os.Stdin = old }()
	if _, err := ReadMasked("Token: "); err == nil || !strings.Contains(err.Error(), "terminal") {
		t.Fatalf("expected terminal error, got %v", err)
	}
}

func TestHumanRenderRedactsCredentialFields(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"name": "db", "password": "should-not-print", "private_key": "also-secret"}, "db credentials reset", "en")
	if strings.Contains(out.String(), "should-not-print") || strings.Contains(out.String(), "also-secret") || strings.Count(out.String(), "[redacted]") != 2 {
		t.Fatalf("credentials leaked in human output: %s", out.String())
	}
}

func TestPasswordResetShowsNewPassword(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"password": "new-password", "private_key": "secret"}, "db credentials reset password db-1", "en")
	if !strings.Contains(out.String(), "new-password") || strings.Contains(out.String(), "secret") {
		t.Fatalf("reset output = %s", out.String())
	}
}

func TestLoginHumanOutputSummarizesAccount(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{
		"name":         "Teste",
		"applications": []any{map[string]any{"name": "private-app"}},
		"plan":         map[string]any{"name": "pro-4"},
	}, "auth login", "pt")
	if got := out.String(); got != "✓ Login realizado como Teste.\n" {
		t.Fatalf("login output = %q", got)
	}
}

func TestWhoamiHumanOutputSummarizesAccount(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"name": "Teste", "plan": map[string]any{"name": "pro-4"}, "applications": []any{map[string]any{"name": "private-app"}}}, "auth whoami", "pt")
	if got := out.String(); !strings.Contains(got, "Teste") || !strings.Contains(got, "Plano") || !strings.Contains(got, "Pro 4") || strings.Contains(got, "pro-4") || strings.Contains(got, "private-app") {
		t.Fatalf("whoami output = %q", got)
	}
}

func TestPlanLabelIsReadable(t *testing.T) {
	for slug, want := range map[string]string{"starter-1": "Starter 1", "starter-2": "Starter 2", "pro-4": "Pro 4", "business-12": "Business 12", "enterprise-32": "Enterprise 32"} {
		if got := planLabel(slug); got != want {
			t.Fatalf("planLabel(%q) = %v, want %q", slug, got, want)
		}
	}
	if got := planLabel(nil); got != nil {
		t.Fatalf("planLabel(nil) = %v", got)
	}
}

func TestPlanErrorsDoNotNameAPlan(t *testing.T) {
	for _, locale := range []string{"pt", "es", "en"} {
		for _, key := range []string{"err_rollback_plan", "err_zero_downtime_plan", "err_auto_rollback_plan"} {
			got := strings.ToLower(text(locale, key))
			for _, name := range []string{"starter", "pro", "business", "enterprise"} {
				if strings.Contains(got, name) {
					t.Fatalf("%s/%s = %q names plan %q", locale, key, got, name)
				}
			}
		}
	}
}

func TestAppListRendersOnlyUsefulColumns(t *testing.T) {
	var out bytes.Buffer
	RenderPaged(&out, []any{map[string]any{
		"name": "demo", "id": "app-1", "ram": 512, "status": "down", "language": "go",
		"subdomain": "demo.vertraweb.app", "domains": []any{}, "owner_id": "private-owner", "owner_plan": "pro-4",
		"created_at": "2026-09-22T12:00:00Z", "start_command": nil,
	}}, "app list", "pt", 5, false)
	got := out.String()
	for _, want := range []string{"NOME", "ID", "MEMÓRIA", "ESTADO", "LINGUAGEM", "DOMÍNIO", "demo", "app-1", "512 MB", "demo.vertraweb.app"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"OWNER", "private-owner", "PLAN", "CRIADO", "START", "<nil>", "map["} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("unexpected %q in:\n%s", unwanted, got)
		}
	}
}

func TestDatabaseListUsesReadableTypeAndMemory(t *testing.T) {
	var out bytes.Buffer
	RenderPaged(&out, []any{map[string]any{"name": "db", "id": "db-1", "type": 3, "ram": 512, "status": "up", "owner_id": "private-owner"}}, "db list", "pt", 5, false)
	got := out.String()
	if !strings.Contains(got, "Redis") || !strings.Contains(got, "512 MB") || !strings.Contains(got, "online") || strings.Contains(got, "Owner") {
		t.Fatalf("database list output = %s", got)
	}
}

func TestAppInfoOmitsInactiveFeaturesAndFormatsMemoryAndSubdomain(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"name": "next-build", "ram": float64(612), "subdomain": nil, "domains": []any{}, "owner_plan": "pro-4", "shield_cooldown": nil}, "app info", "pt")
	got := out.String()
	for _, want := range []string{"612 MB", "Não configurado", "Domínios"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"shield_cooldown", "<nil>", "owner_plan", "Owner plan"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("unexpected %q in:\n%s", unwanted, got)
		}
	}
}

func TestAppListShowsFoldersAndFavorites(t *testing.T) {
	var out bytes.Buffer
	Render(&out, []any{map[string]any{"name": "demo", "id": "app-1", "ram": float64(512), "status": "up", "language": "go", "favorite": true, "folder": "Produção"}}, "app list", "pt")
	got := out.String()
	for _, want := range []string{"★ demo", "PASTA", "Produção", "● online"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestStatusAllDerivesStateFromRunning(t *testing.T) {
	var out bytes.Buffer
	Render(&out, []any{
		map[string]any{"id": "a", "cpu": "1%", "ram": "10 MB", "running": true, "uptime": float64(90000)},
		map[string]any{"id": "b", "cpu": "0%", "ram": "0 MB", "running": false, "uptime": nil},
	}, "app status --all", "en")
	got := out.String()
	for _, want := range []string{"STATUS", "● online", "○ offline", "1d 1h"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "RUNNING") || strings.Contains(got, "false") {
		t.Fatalf("raw running flag leaked:\n%s", got)
	}
}

func TestDetailSummarizesNestedValuesAndHidesInternals(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{
		"name": "ws", "owner_id": "secret-owner", "owner": map[string]any{"display_name": "alice"},
		"roles": []any{map[string]any{"name": "Admin"}, map[string]any{"name": "Viewer"}}, "description": nil,
	}, "workspace info ws-1", "en")
	got := out.String()
	for _, want := range []string{"alice", "Admin, Viewer"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"secret-owner", "map[", "Description"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("unexpected %q in:\n%s", unwanted, got)
		}
	}
}

func TestActionsPrintSuccessLine(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"status": "success"}, "app restart abc", "pt")
	if got := out.String(); got != "✓ Aplicação reiniciada.\n" {
		t.Fatalf("restart output = %q", got)
	}
	out.Reset()
	Render(&out, nil, "folder delete f1 --yes", "en")
	if got := out.String(); got != "✓ Done.\n" {
		t.Fatalf("generic action output = %q", got)
	}
}

func TestNormalizeFoldsAliases(t *testing.T) {
	for in, want := range map[string]string{"apps ls --all": "app list", "deploy abc": "app commit", "me": "auth whoami", "app env unset K": "app env delete", "link --show": "link show", "database get x": "db info"} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppListShowsLiveUsageFromStatusCall(t *testing.T) {
	var out bytes.Buffer
	Render(&out, []any{
		map[string]any{"name": "api", "id": "a", "status": "up", "cpu": "3.20%", "ram": float64(512), "ram_used": "45.10 MB", "language": "go"},
		map[string]any{"name": "bot", "id": "b", "status": "down", "cpu": "0.00%", "ram": float64(256), "ram_used": "0.00 MB", "language": "python"},
	}, "app list", "en")
	got := out.String()
	for _, want := range []string{"CPU", "3.20%", "45.10 / 512 MB", "256 MB", "● online", "○ offline", "2 applications · 1 online"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "0.00%") {
		t.Fatalf("stopped app should not show CPU:\n%s", got)
	}
}

func TestProjectsMergesAppsAndDatabases(t *testing.T) {
	var out bytes.Buffer
	Render(&out, []any{
		map[string]any{"name": "api", "id": "a", "kind": "application", "runtime": "go", "status": "up", "cpu": "1%", "ram": float64(512), "ram_used": "40 MB"},
		map[string]any{"name": "cache", "id": "d", "kind": "database", "type": float64(3), "status": "down", "ram": float64(256)},
	}, "projects", "pt")
	got := out.String()
	for _, want := range []string{"App", "Banco", "Redis", "go", "40 / 512 MB", "1 aplicação · 1 banco de dados · 1 online"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestStatusShowsNameAndMemoryLimit(t *testing.T) {
	var out bytes.Buffer
	status := map[string]any{"id": "a", "status": "up", "running": true, "cpu": "0.01%", "ram": "175.91 MB"}
	Render(&out, WithResources(status, map[string]Resource{"a": {Name: "api", RAM: 612}}), "app status a", "en")
	if got := out.String(); !strings.Contains(got, "175.91 / 612 MB") || !strings.Contains(got, "api") {
		t.Fatalf("status output:\n%s", got)
	}
	out.Reset()
	Render(&out, WithResources([]any{map[string]any{"id": "b", "running": false, "cpu": "0%", "ram": "0.00 MB"}}, map[string]Resource{"b": {Name: "bot", RAM: 256}}), "db status --all", "en")
	if got := out.String(); !strings.Contains(got, "bot") || !strings.Contains(got, "256 MB") || strings.Contains(got, "0.00 MB") {
		t.Fatalf("status --all output:\n%s", got)
	}
}

func TestShieldPauseIsShownInListAndDetail(t *testing.T) {
	until := time.Now().Add(15 * time.Minute).UTC().Format(time.RFC3339)
	shield := map[string]any{"until": until, "reason": "burst", "direction": "in", "strikes": float64(2)}
	var out bytes.Buffer
	Render(&out, []any{map[string]any{"name": "api", "id": "a", "status": "down", "ram": float64(512), "shield_cooldown": shield}}, "app list", "pt")
	if got := out.String(); !strings.Contains(got, "⛨ shield") || !strings.Contains(got, "1 pausado(s) pelo Vertra Shield") {
		t.Fatalf("list output:\n%s", got)
	}
	out.Reset()
	Render(&out, map[string]any{"name": "api", "id": "a", "status": "down", "shield_cooldown": shield}, "app info a", "pt")
	got := out.String()
	for _, want := range []string{"Vertra Shield", "Pausado até", "Ocorrência nº 2", "pico de tráfego de entrada", "aumentar a RAM"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	out.Reset()
	expired := map[string]any{"until": time.Now().Add(-time.Minute).UTC().Format(time.RFC3339), "reason": "burst", "direction": "in"}
	Render(&out, map[string]any{"name": "api", "id": "a", "status": "down", "shield_cooldown": expired}, "app info a", "pt")
	if strings.Contains(out.String(), "Shield") {
		t.Fatalf("expired cooldown shown:\n%s", out.String())
	}
}

func TestMemoryColorThresholds(t *testing.T) {
	if memoryColor("100 MB", 512) != nil || memoryColor("420 MB", 512) == nil || memoryColor("500.00 MB", 512) == nil {
		t.Fatal("unexpected memory thresholds")
	}
	old := colorOn
	colorOn = true
	defer func() { colorOn = old }()
	if memoryColor("420 MB", 512)("x") != Yellow("x") || memoryColor("500 MB", 512)("x") != Red("x") {
		t.Fatal("80% should be yellow and 95% red")
	}
}

func TestStatusWordBuildingIsLocalized(t *testing.T) {
	for locale, want := range map[string]string{"pt": "construindo", "en": "building", "es": "construyendo"} {
		got, _ := statusWord(map[string]any{"status": "building"}, locale)
		if !strings.Contains(got, want) {
			t.Fatalf("%s: %q lacks %q", locale, got, want)
		}
	}
}

func TestStatusWordRestoringIsLocalizedAndAbsentIsIgnored(t *testing.T) {
	for locale, want := range map[string]string{"pt": "restaurando", "en": "restoring", "es": "restaurando"} {
		got, _ := statusWord(map[string]any{"status": "down", "running": false, "restore_job_id": "job-1"}, locale)
		if !strings.Contains(got, want) {
			t.Fatalf("%s: %q lacks %q", locale, got, want)
		}
	}
	for _, item := range []map[string]any{{"status": "up"}, {"status": "up", "restore_job_id": nil}, {"status": "up", "restore_job_id": ""}} {
		if got, _ := statusWord(item, "en"); strings.Contains(got, "restoring") {
			t.Fatalf("%v: %q must not say restoring", item, got)
		}
	}
}

func domainRow(hostname, status string, extra map[string]any) map[string]any {
	row := map[string]any{"id": "d-" + hostname, "hostname": hostname, "status": status, "ssl_status": "pending", "port": float64(80), "path_prefix": nil, "redirect_to": nil, "companion_of": nil, "apex": false, "redirect_status": float64(308), "created_at": "2026-10-20T12:00:00Z"}
	for k, v := range extra {
		row[k] = v
	}
	return row
}

func TestAppListShowsPrimaryDomainAndCountsTheRest(t *testing.T) {
	var out bytes.Buffer
	RenderPaged(&out, []any{map[string]any{
		"name": "demo", "id": "app-1", "ram": 512, "status": "up", "subdomain": "demo.vertraweb.app",
		"domains": []any{
			domainRow("www.shop.com", "active", map[string]any{"companion_of": "d-shop.com", "redirect_to": "d-shop.com"}),
			domainRow("shop.com", "active", nil),
			domainRow("api.shop.com", "pending", nil),
		},
	}}, "app list", "pt", 5, false)
	got := out.String()
	if !strings.Contains(got, "shop.com") || !strings.Contains(got, "+2") || strings.Contains(got, "demo.vertraweb.app") {
		t.Fatalf("domain column:\n%s", got)
	}
}

func TestAppInfoListsEveryDomain(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"name": "demo", "domains": []any{domainRow("shop.com", "active", nil), domainRow("www.shop.com", "active", map[string]any{"companion_of": "d-shop.com"})}}, "app info", "en")
	got := out.String()
	if !strings.Contains(got, "Domains") || !strings.Contains(got, "shop.com, www.shop.com") {
		t.Fatalf("info output:\n%s", got)
	}
}

func TestDomainsListRendersStatusAndPort(t *testing.T) {
	var out bytes.Buffer
	RenderPaged(&out, []any{domainRow("shop.com", "active", map[string]any{"ssl_status": "active", "port": float64(3000), "path_prefix": "/api"}), domainRow("old.com", "moved", nil)}, "app domains list", "pt", 5, false)
	got := out.String()
	for _, want := range []string{"DOMÍNIO", "SSL", "PORTA", "shop.com", "3000", "/api", "old.com", "moved"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	for _, unwanted := range []string{"map[", "<nil>", "apex", "companion"} {
		if strings.Contains(got, unwanted) {
			t.Fatalf("unexpected %q in:\n%s", unwanted, got)
		}
	}
}

func TestNormalizeDomainsCommands(t *testing.T) {
	for in, want := range map[string]string{
		"app domains list": "app domains list", "apps domains ls x": "app domains list", "app domains add a.com --app x": "app domains add",
		"app domains remove a.com": "app domains delete", "app domains dns a.com": "app domains dns",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAutoRestartHasALabelInEveryLanguage(t *testing.T) {
	for locale, want := range map[string]string{"pt": "Reiniciar automaticamente", "en": "Restart automatically", "es": "Reiniciar automáticamente"} {
		var out bytes.Buffer
		Render(&out, map[string]any{"id": "app-1", "name": "x", "auto_restart": false}, "app info app-1", locale)
		if !strings.Contains(out.String(), want) {
			t.Errorf("%s: %s", locale, out.String())
		}
	}
}

func TestDatabaseCreateShowsThePasswordOnceAndDbInfoStillRedacts(t *testing.T) {
	data := map[string]any{"id": "db-1", "name": "meu-db", "password": "pw-once"}
	var created, info bytes.Buffer
	Render(&created, data, "db create --name meu-db", "en")
	if !strings.Contains(created.String(), "pw-once") || !strings.Contains(created.String(), "db credentials reset password") {
		t.Fatalf("create output = %s", created.String())
	}
	Render(&info, map[string]any{"id": "db-1", "name": "meu-db", "password": "pw-once"}, "db info db-1", "en")
	if strings.Contains(info.String(), "pw-once") || !strings.Contains(info.String(), "[redacted]") {
		t.Fatalf("info output = %s", info.String())
	}
}

func TestLegacyHostShowsOnlyWhenTrue(t *testing.T) {
	var yes, no bytes.Buffer
	Render(&yes, map[string]any{"id": "db-1", "name": "x", "legacy_host": true}, "db info db-1", "en")
	Render(&no, map[string]any{"id": "db-1", "name": "x", "legacy_host": false}, "db info db-1", "en")
	if !strings.Contains(yes.String(), "Legacy host") || strings.Contains(no.String(), "Legacy host") {
		t.Fatalf("yes=%s no=%s", yes.String(), no.String())
	}
}

func TestRenderMetricsListsEventsInThreeLanguages(t *testing.T) {
	points := func() []any {
		return []any{
			map[string]any{"cpu": 1.0, "ram": 2.0, "storage": 3.0, "date": "2026-11-24T10:00:00Z", "network": []any{1.0, 2.0}, "events": []any{
				map[string]any{"at": "2026-11-24T10:03:00Z", "kind": "auto_restart", "out_of_memory": false},
				map[string]any{"at": "2026-11-24T10:01:00Z", "kind": "crash", "out_of_memory": true},
			}},
			map[string]any{"cpu": 1.0, "ram": 2.0, "storage": 3.0, "date": "2026-11-24T10:05:00Z", "network": []any{1.0, 2.0}, "events": []any{
				map[string]any{"at": "2026-11-24T10:06:00Z", "kind": "restart", "out_of_memory": false},
				map[string]any{"at": "2026-11-24T10:07:00Z", "kind": "other\x1b[2J", "out_of_memory": false},
			}},
		}
	}
	want := map[string][]string{
		"pt": {"EVENTOS", "Falha (sem memória)", "Reinício automático", "Reinício"},
		"en": {"EVENTS", "Failure (out of memory)", "Automatic restart", "Restart"},
		"es": {"EVENTOS", "Fallo (sin memoria)", "Reinicio automático", "Reinicio"},
	}
	for locale, parts := range want {
		for _, command := range []string{"app metrics --table", "db metrics"} {
			var out bytes.Buffer
			Render(&out, points(), command, locale)
			got := out.String()
			last := strings.Index(got, parts[0])
			if last < 0 {
				t.Fatalf("%s %s: no events heading:\n%s", locale, command, got)
			}
			for _, part := range parts[1:] {
				i := strings.Index(got[last:], part)
				if i < 0 {
					t.Fatalf("%s %s: missing %q after the previous event:\n%s", locale, command, part, got)
				}
				last += i
			}
			if strings.Contains(got, "\x1b") {
				t.Fatalf("%s %s: escape sequence in output: %q", locale, command, got)
			}
		}
	}
}

func TestRenderMetricsWithoutEventsHasNoEventsSection(t *testing.T) {
	var out bytes.Buffer
	Render(&out, []any{map[string]any{"cpu": 1.0, "ram": 2.0, "storage": 3.0, "date": "2026-11-24T10:00:00Z", "network": []any{}, "events": []any{}}}, "app metrics", "en")
	if strings.Contains(strings.ToUpper(out.String()), "EVENTS") {
		t.Fatalf("unexpected events section:\n%s", out.String())
	}
}

func TestAppAndDatabaseListShowRegionAndNode(t *testing.T) {
	var out bytes.Buffer
	RenderPaged(&out, []any{map[string]any{"name": "demo", "id": "app-1", "ram": 512, "status": "up", "region": "sp", "node": "amethyst"}}, "app list", "en", 5, false)
	RenderPaged(&out, []any{map[string]any{"name": "db", "id": "db-1", "type": 3, "ram": 512, "status": "up", "region": "ny", "node": "amethyst"}}, "db list", "pt", 5, false)
	got := out.String()
	for _, want := range []string{"REGION", "NODE", "amethyst", "REGIÃO", "NÓ"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestDetailShowsRegionAndNode(t *testing.T) {
	var out bytes.Buffer
	Render(&out, map[string]any{"name": "demo", "id": "app-1", "region": "sp", "node": "amethyst"}, "app info app-1", "en")
	got := out.String()
	for _, want := range []string{"Region", "sp", "Node", "amethyst"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
}

func TestStatusWordShowsMoving(t *testing.T) {
	word, _ := statusWord(map[string]any{"running": true, "move_job_id": "mv-1"}, "en")
	if word != "● moving region" {
		t.Fatalf("word = %q", word)
	}
}
