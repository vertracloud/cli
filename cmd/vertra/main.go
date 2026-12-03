package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vertracloud/cli/internal/apps"
	"github.com/vertracloud/cli/internal/blob"
	"github.com/vertracloud/cli/internal/config"
	"github.com/vertracloud/cli/internal/databases"
	"github.com/vertracloud/cli/internal/images"
	"github.com/vertracloud/cli/internal/local"
	"github.com/vertracloud/cli/internal/resources"
	"github.com/vertracloud/cli/internal/stacks"
	"github.com/vertracloud/cli/internal/templates"
	"github.com/vertracloud/cli/internal/ui"
	"github.com/vertracloud/sdk-api-go/rest"
	"github.com/vertracloud/sdk-api-go/vertracloud"
)

var version = "0.1.0-dev"
var apiBaseURL = "https://api.vertracloud.app"

// currentBlobBaseURL is empty by default: the SDK then uses its own Blob host.
func currentBlobBaseURL() string {
	return os.Getenv("VERTRA_BLOB_URL")
}

func currentAPIBaseURL() string {
	if value := os.Getenv("VERTRA_API_URL"); value != "" {
		return value
	}
	return apiBaseURL
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, out, errOut io.Writer) int {
	jsonMode := false
	explicitLocale := ""
	filtered := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonMode = true
		case args[i] == "--lang" && i+1 < len(args):
			i++
			explicitLocale = args[i]
		case strings.HasPrefix(args[i], "--lang="):
			explicitLocale = strings.TrimPrefix(args[i], "--lang=")
		default:
			filtered = append(filtered, args[i])
		}
	}
	args = filtered
	helpConfig, _ := config.Load()
	locale := config.Locale(helpConfig, explicitLocale)
	ui.Locale = locale
	if wantsHelp(args) {
		printHelp(out, args, locale)
		return 0
	}
	if len(args) == 0 {
		printHelp(out, args, locale)
		return 0
	}
	if len(args) == 1 && (args[0] == "-v" || args[0] == "--version") {
		fmt.Fprintln(out, version)
		return 0
	}
	cfg, err := config.Load()
	if err != nil {
		return fail(errOut, jsonMode, "CONFIG_ERROR", err)
	}
	locale = config.Locale(cfg, explicitLocale)
	ui.Locale = locale
	if args[0] == "auth" && len(args) > 1 && args[1] == "logout" {
		cfg.APIKey = ""
		if err := config.Save(cfg); err != nil {
			return fail(errOut, jsonMode, "CONFIG_ERROR", err)
		}
		return emit(out, map[string]bool{"logged_out": true}, jsonMode, locale, args)
	}
	if args[0] == "unlink" {
		cwd, err := os.Getwd()
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		if err := local.SetProjectID(cwd, ""); err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		return emit(out, json.RawMessage("null"), jsonMode, locale, args)
	}
	if args[0] == "link" && len(args) > 1 && args[1] == "--show" {
		cwd, err := os.Getwd()
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		data, err := local.ReadProject(cwd)
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		if data == nil {
			return emit(out, json.RawMessage("null"), jsonMode, locale, args)
		}
		return emit(out, data, jsonMode, locale, args)
	}
	if args[0] == "zip" {
		cwd, err := os.Getwd()
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		name := filepath.Base(cwd) + ".zip"
		if err := local.Zip(cwd, filepath.Join(cwd, name)); err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		return emit(out, map[string]string{"file": name}, jsonMode, locale, args)
	}
	if args[0] == "doctor" {
		cwd, err := os.Getwd()
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		if len(args) == 3 && args[1] == "--path" {
			cwd = args[2]
		} else if len(args) != 1 {
			return fail(errOut, jsonMode, "INVALID_ARGUMENT", errors.New("use doctor [--path <dir>]"))
		}
		result, err := local.Doctor(cwd)
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		project, err := local.ReadProject(cwd)
		if err != nil {
			return fail(errOut, jsonMode, "LOCAL_ERROR", err)
		}
		if runtime := project["VERSION"]; runtime != "" && runtime != "recommended" && runtime != "latest" && runtime != "auto" && config.APIKey(cfg) != "" {
			if rc, err := rest.NewClient(config.APIKey(cfg), rest.WithBaseURL(currentAPIBaseURL()), rest.WithTimeout(1500*time.Millisecond)); err == nil {
				runtimes, err := vertracloud.New(rc).Apps.Runtimes(ctx)
				if err == nil && !knownRuntime(runtimes, runtime) {
					result.Checks = append(result.Checks, local.Check{ID: "config_version", Level: "warn", Message: "VERSION not found in available runtimes: " + runtime})
					result.Summary.Warnings++
				}
			}
		}
		code := emit(out, result, jsonMode, locale, args)
		if result.Summary.Errors > 0 {
			return 1
		}
		return code
	}
	if args[0] == "status" {
		if len(args) != 1 {
			return fail(errOut, jsonMode, "INVALID_ARGUMENT", errors.New("status takes no arguments"))
		}
		data, err := vertracloud.New(rest.NewPublicClient(rest.WithBaseURL(currentAPIBaseURL()), rest.WithUserAgent("vertra-cli/"+version))).Status.Get(ctx)
		if err != nil {
			return fail(errOut, jsonMode, "COMMAND_FAILED", err)
		}
		return emit(out, data, jsonMode, locale, args)
	}
	if args[0] == "lang" || args[0] == "language" || args[0] == "locale" {
		if len(args) == 1 {
			return emit(out, map[string]any{"current": config.Locale(cfg, explicitLocale), "available": []string{"pt", "en", "es"}}, jsonMode, locale, args)
		}
		if args[1] != "pt" && args[1] != "en" && args[1] != "es" {
			return fail(errOut, jsonMode, "INVALID_ARGUMENT", errors.New("locale must be pt, en or es"))
		}
		cfg.Locale = args[1]
		if err := config.Save(cfg); err != nil {
			return fail(errOut, jsonMode, "CONFIG_ERROR", err)
		}
		return emit(out, map[string]string{"locale": cfg.Locale}, jsonMode, locale, args)
	}
	if args[0] == "auth" && len(args) > 1 && args[1] == "login" {
		key := ""
		for i := 2; i < len(args); i++ {
			if args[i] == "--token" && i+1 < len(args) {
				key = args[i+1]
				i++
			} else if strings.HasPrefix(args[i], "--token=") {
				key = strings.TrimPrefix(args[i], "--token=")
			}
		}
		if key == "" {
			if jsonMode {
				return fail(errOut, true, "INVALID_ARGUMENT", errors.New("use auth login --token <key>"))
			}
			var promptErr error
			key, promptErr = ui.ReadMasked(loginPrompt(locale))
			if promptErr != nil {
				return fail(errOut, false, "INVALID_ARGUMENT", promptErr)
			}
			if key == "" {
				return fail(errOut, false, "INVALID_ARGUMENT", errors.New(loginRequired(locale)))
			}
		}
		rc, err := rest.NewClient(key, rest.WithBaseURL(currentAPIBaseURL()))
		if err != nil {
			return fail(errOut, jsonMode, "INVALID_ARGUMENT", err)
		}
		user, err := vertracloud.New(rc).Account.Get(ctx)
		if err != nil {
			return fail(errOut, jsonMode, "LOGIN_FAILED", err)
		}
		cfg.APIKey = key
		if err := config.Save(cfg); err != nil {
			return fail(errOut, jsonMode, "CONFIG_ERROR", err)
		}
		return emit(out, user, jsonMode, locale, args)
	}
	key := config.APIKey(cfg)
	if key == "" {
		return fail(errOut, jsonMode, "NOT_AUTHENTICATED", errors.New("set VERTRA_API_KEY or run auth login --token <key>"))
	}
	if destructive, label := destructivePath(args, locale); destructive && !hasYes(args) {
		if jsonMode || !interactive() {
			return fail(errOut, jsonMode, "CONFIRMATION_REQUIRED", errors.New(label))
		}
		confirmed, confirmErr := askConfirm(label)
		if confirmErr != nil {
			return fail(errOut, false, "CONFIRMATION_REQUIRED", confirmErr)
		}
		if !confirmed {
			return cancelledExit(errOut, locale, false)
		}
		args = append(args, "--yes")
	}
	rc, err := rest.NewClient(key, rest.WithBaseURL(currentAPIBaseURL()), rest.WithUserAgent("vertra-cli/"+version))
	if err != nil {
		return fail(errOut, jsonMode, "INVALID_ARGUMENT", err)
	}
	client := vertracloud.New(rc, vertracloud.WithBlobBaseURL(currentBlobBaseURL()))
	var data any
	switch args[0] {
	case "auth":
		if len(args) != 2 || args[1] != "whoami" {
			err = errors.New("unknown auth command")
		} else {
			data, err = client.Account.Get(ctx)
		}
	case "profile", "me":
		data, err = client.Account.Get(ctx)
	case "link":
		id := ""
		if len(args) == 2 {
			id = args[1]
		}
		if len(args) == 1 {
			if !ui.IsInteractive() {
				err = errors.New("link requires an app id or an interactive terminal")
				break
			}
			var account vertracloud.AccountInfo
			account, err = client.Account.Get(ctx)
			if err != nil {
				break
			}
			choices := make([]ui.Choice, 0, len(account.Applications))
			for _, app := range account.Applications {
				choices = append(choices, ui.Choice{ID: app.ID, Label: app.Name, Hint: app.ID})
			}
			id, err = ui.PickID(linkPickerLabel(locale), choices)
			if err != nil {
				break
			}
		} else if len(args) != 2 {
			err = errors.New("use link [<app-id>] or link --show")
			break
		}
		var app vertracloud.Application
		app, err = client.Apps.Get(ctx, id)
		if err == nil {
			var cwd string
			cwd, err = os.Getwd()
			if err == nil {
				err = local.SetProjectID(cwd, app.ID)
				data = map[string]string{"id": app.ID, "name": app.Name, "path": filepath.Join(cwd, local.ProjectFile)}
			}
		}
	case "app", "apps":
		if len(args) < 2 {
			err = errors.New("missing app command")
		} else {
			if args[1] == "logs" && follows(args[2:]) {
				if jsonMode {
					data, err = apps.RunWithOptions(ctx, client, "logs", args[2:], true)
					break
				}
				if err := apps.Follow(ctx, client, args[2:], out); err != nil {
					return fail(errOut, jsonMode, "COMMAND_FAILED", err)
				}
				return 0
			}
			data, err = apps.RunWithOptions(ctx, client, args[1], args[2:], jsonMode)
		}
	case "image", "images":
		if len(args) < 2 {
			err = errors.New("missing image command")
			break
		}
		if args[1] == "logs" && !jsonMode {
			if err := images.StreamLogs(ctx, client, args[2:], out); err != nil {
				return finish(out, errOut, jsonMode, locale, nil, err, args)
			}
			return 0
		}
		data, err = images.RunWithREST(ctx, client, rc, args[1], args[2:], jsonMode)
	case "template", "templates":
		if len(args) < 2 {
			err = errors.New("missing template command")
			break
		}
		data, err = templates.Run(ctx, client, args[1], args[2:], jsonMode, errOut)
		var invalid *templates.ValidationError
		if errors.As(err, &invalid) {
			// A manifest with problems: print the findings (or the JSON), then fail.
			emit(out, invalid.Result, jsonMode, locale, args)
			return 1
		}
	case "stack", "stacks":
		if len(args) < 2 {
			err = errors.New("missing stack command")
			break
		}
		data, err = stacks.Run(ctx, client, args[1], args[2:], jsonMode, errOut)
	case "logs":
		if follows(args[1:]) {
			if jsonMode {
				data, err = apps.RunWithOptions(ctx, client, "logs", args[1:], true)
				break
			}
			if err := apps.Follow(ctx, client, args[1:], out); err != nil {
				return fail(errOut, jsonMode, "COMMAND_FAILED", err)
			}
			return 0
		}
		data, err = apps.RunWithOptions(ctx, client, "logs", args[1:], jsonMode)
	case "upload":
		data, err = apps.RunWithOptions(ctx, client, args[0], args[1:], jsonMode)
	case "commit", "push", "deploy":
		data, err = apps.RunWithOptions(ctx, client, canonicalAppCommand(args[0]), args[1:], jsonMode)
	case "db", "database":
		if len(args) < 2 {
			err = errors.New("missing db command")
		} else {
			data, err = databases.Run(ctx, client, args[1], args[2:])
		}
	case "projects", "project", "proj":
		data, err = projects(ctx, client, args[1:])
	case "blob":
		if len(args) < 2 {
			err = errors.New("missing blob command")
		} else {
			data, err = blob.Run(ctx, client, args[1], args[2:], errOut)
		}
	case "workspace", "ws", "snapshot", "snapshots", "folder", "favorite", "fav":
		data, err = resources.Run(ctx, client, args[0], args[1:])
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}
	return finish(out, errOut, jsonMode, locale, data, err, args)
}

// exitCancelled is the exit status when the person declines a confirmation:
// the same as any other failure, told apart by the CANCELLED code in --json.
const exitCancelled = 1

var (
	interactive = ui.IsInteractive
	askConfirm  = ui.Confirm
)

func cancelledExit(errOut io.Writer, locale string, jsonMode bool) int {
	fail(errOut, jsonMode, "CANCELLED", errors.New(cancelled(locale)))
	return exitCancelled
}

func finish(out, errOut io.Writer, jsonMode bool, locale string, data any, err error, args []string) int {
	if errors.Is(err, apps.ErrCancelled) {
		return cancelledExit(errOut, locale, jsonMode)
	}
	if err != nil {
		return fail(errOut, jsonMode, "COMMAND_FAILED", err)
	}
	return emit(out, data, jsonMode, locale, args)
}

// projects lists applications and databases together, reusing both list
// commands (each already merges the live /status call) in parallel.
func projects(ctx context.Context, client *vertracloud.Client, args []string) (any, error) {
	if len(args) > 0 && (args[0] == "list" || args[0] == "ls") {
		args = args[1:]
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "--filter") {
			return nil, errors.New("projects does not support --filter; use app list or db list")
		}
	}
	type result struct {
		data any
		err  error
	}
	dbCh := make(chan result, 1)
	go func() {
		data, err := databases.Run(ctx, client, "list", args)
		dbCh <- result{data, err}
	}()
	appData, appErr := apps.RunWithOptions(ctx, client, "list", args, false)
	db := <-dbCh
	if appErr != nil {
		return nil, appErr
	}
	if db.err != nil {
		return nil, db.err
	}
	appList, dbList := appData.(ui.Presentation), db.data.(ui.Presentation)
	var rows []map[string]any
	for _, row := range appList.Human.([]map[string]any) {
		row["kind"], row["runtime"] = "application", row["language"]
		rows = append(rows, row)
	}
	for _, row := range dbList.Human.([]map[string]any) {
		row["kind"] = "database"
		rows = append(rows, row)
	}
	return ui.Presentation{JSON: map[string]any{"applications": appList.JSON, "databases": dbList.JSON}, Human: rows}, nil
}

func knownRuntime(runtimes vertracloud.ApplicationRuntimes, version string) bool {
	for _, runtime := range runtimes {
		if runtime.Recommended == version || runtime.Latest == version {
			return true
		}
		for _, specific := range runtime.Specific {
			if specific == version {
				return true
			}
		}
	}
	return false
}

func follows(args []string) bool {
	for _, arg := range args {
		if arg == "-f" || arg == "--follow" || arg == "--realtime" {
			return true
		}
	}
	return false
}

func canonicalAppCommand(command string) string {
	if command == "push" || command == "deploy" {
		return "commit"
	}
	return command
}

func write(out io.Writer, data any) int {
	if data == nil {
		data = map[string]bool{"ok": true}
	}
	if presentation, ok := data.(ui.Presentation); ok {
		data = presentation.JSON
	}
	if err := json.NewEncoder(out).Encode(data); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func emit(out io.Writer, data any, jsonMode bool, locale string, args []string) int {
	if jsonMode {
		return write(out, data)
	}
	command := strings.Join(args, " ")
	pageSize, all := listOutputOptions(args)
	ui.RenderPaged(out, data, command, locale, pageSize, all)
	return 0
}

func listOutputOptions(args []string) (int, bool) {
	if len(args) < 2 || (args[0] != "app" && args[0] != "apps" && args[0] != "db" && args[0] != "database") || args[1] != "list" && args[1] != "ls" {
		return 0, true
	}
	pageSize, all := 0, false
	for i := 2; i < len(args); i++ {
		if args[i] == "--all" || args[i] == "-A" {
			all = true
		}
		if args[i] == "--page-size" && i+1 < len(args) {
			if n, err := strconv.Atoi(args[i+1]); err == nil {
				pageSize = n
			}
			i++
		} else if strings.HasPrefix(args[i], "--page-size=") {
			if n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--page-size=")); err == nil {
				pageSize = n
			}
		}
	}
	return pageSize, all
}

func wantsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--help" || arg == "-h" || arg == "help" {
			return true
		}
	}
	return false
}

type helpEntry struct {
	use  string
	desc [3]string // pt, en, es
}

type helpSection struct {
	title   [3]string
	entries []helpEntry
}

var topHelp = []helpSection{
	{[3]string{"Primeiros passos", "Getting started", "Primeros pasos"}, []helpEntry{
		{"auth login", [3]string{"Entra com sua chave de API", "Sign in with your API key", "Inicia sesión con tu clave de API"}},
		{"link [<app-id>]", [3]string{"Vincula esta pasta a uma aplicação", "Link this directory to an application", "Vincula esta carpeta a una aplicación"}},
		{"deploy [--restart]", [3]string{"Envia os arquivos da pasta para a aplicação", "Upload this directory to the application", "Sube esta carpeta a la aplicación"}},
		{"logs [--follow]", [3]string{"Mostra os logs da aplicação", "Show application logs", "Muestra los logs de la aplicación"}},
	}},
	{[3]string{"Recursos", "Resources", "Recursos"}, []helpEntry{
		{"projects", [3]string{"Lista apps e bancos juntos, com estado", "List apps and databases together, with status", "Lista apps y bases de datos juntas, con estado"}},
		{"app", [3]string{"Aplicações: deploy, versões e rollback, estado, logs, variáveis, arquivos e rede", "Applications: deploy, releases and rollback, status, logs, env, files and network", "Aplicaciones: deploy, versiones y rollback, estado, logs, variables, archivos y red"}},
		{"image", [3]string{"Imagens Docker: build, lista, rebuild, logs e apps a partir da imagem", "Docker images: build, list, rebuild, logs and apps from an image", "Imágenes Docker: build, lista, rebuild, logs y apps desde la imagen"}},
		{"template", [3]string{"Templates: catálogo, validar, usar (deploy), criar privados e links de compartilhamento", "Templates: catalog, validate, use (deploy), create private ones and share links", "Plantillas: catálogo, validar, usar (deploy), crear privadas y enlaces para compartir"}},
		{"stack", [3]string{"Stacks: grupos de apps, bancos e Blob criados por templates; ver, atualizar e excluir", "Stacks: groups of apps, databases and Blob created by templates; view, update and delete", "Stacks: grupos de apps, bases de datos y Blob creados por plantillas; ver, actualizar y eliminar"}},
		{"db", [3]string{"Bancos de dados: criar, estado, credenciais", "Databases: create, status, credentials", "Bases de datos: crear, estado, credenciales"}},
		{"workspace", [3]string{"Workspaces, membros, convites e funções", "Workspaces, members, invites and roles", "Espacios de trabajo, miembros, invitaciones y roles"}},
		{"snapshot", [3]string{"Cria, baixa e restaura snapshots", "Create, download and restore snapshots", "Crea, descarga y restaura snapshots"}},
		{"folder", [3]string{"Organiza recursos em pastas", "Organize resources in folders", "Organiza recursos en carpetas"}},
		{"favorite", [3]string{"Marca recursos como favoritos", "Mark resources as favorites", "Marca recursos como favoritos"}},
		{"blob", [3]string{"Blob Storage: envia, baixa, lista e apaga arquivos", "Blob Storage: upload, download, list and delete files", "Blob Storage: sube, descarga, lista y borra archivos"}},
	}},
	{[3]string{"Conta e utilitários", "Account and tools", "Cuenta y utilidades"}, []helpEntry{
		{"auth whoami", [3]string{"Mostra a conta conectada", "Show the signed-in account", "Muestra la cuenta conectada"}},
		{"auth logout", [3]string{"Remove a chave salva", "Remove the saved key", "Elimina la clave guardada"}},
		{"doctor", [3]string{"Verifica o projeto antes do deploy", "Check the project before deploying", "Revisa el proyecto antes del deploy"}},
		{"zip", [3]string{"Compacta a pasta atual", "Zip the current directory", "Comprime la carpeta actual"}},
		{"status", [3]string{"Estado da plataforma", "Platform status", "Estado de la plataforma"}},
		{"lang [pt|en|es]", [3]string{"Mostra ou troca o idioma", "Show or change the language", "Muestra o cambia el idioma"}},
	}},
}

var groupHelp = map[string][]helpEntry{
	"auth": {
		{"login [--token <key>]", [3]string{"Entra com sua chave de API", "Sign in with your API key", "Inicia sesión con tu clave de API"}},
		{"whoami", [3]string{"Mostra a conta conectada", "Show the signed-in account", "Muestra la cuenta conectada"}},
		{"logout", [3]string{"Remove a chave salva", "Remove the saved key", "Elimina la clave guardada"}},
	},
	"app": {
		{"list [--workspace <id>] [--filter k=v]", [3]string{"Lista suas aplicações", "List your applications", "Lista tus aplicaciones"}},
		{"info [<id>]", [3]string{"Detalhes da aplicação", "Application details", "Detalles de la aplicación"}},
		{"status [<id>|--all]", [3]string{"CPU, memória e tempo ativo", "CPU, memory and uptime", "CPU, memoria y tiempo activo"}},
		{"logs [<id>] [--follow]", [3]string{"Logs, ou acompanha em tempo real", "Logs, or follow them live", "Logs, o síguelos en vivo"}},
		{"metrics [<id>] [--range 10m|30m|24h]", [3]string{"Histórico de uso", "Usage history", "Historial de uso"}},
		{"analytics [<id>] [--start <RFC3339>] [--end <RFC3339>] [--compare] [--compare-start <RFC3339>] [--breakdowns a,b] [--limit N] [filtros]", [3]string{"Tráfego do site: visitas, requisições, erros e os principais valores por país, rota, origem e mais. Sem --start/--end, as últimas 24 h. --compare traz o período anterior; --compare-start escolhe o início do período comparado (mesmo tamanho da janela). Filtros: --country --edge-location --host --path --method --status --protocol --device --os --browser --referer --asn --ip --content-type --cache-status --bot", "Site traffic: visits, requests, errors and the top values by country, path, referer and more. Without --start/--end, the last 24 h. --compare adds the previous period; --compare-start picks where the compared period starts (same length as the window). Filters: --country --edge-location --host --path --method --status --protocol --device --os --browser --referer --asn --ip --content-type --cache-status --bot", "Tráfico del sitio: visitas, solicitudes, errores y los valores principales por país, ruta, origen y más. Sin --start/--end, las últimas 24 h. --compare trae el período anterior; --compare-start elige el inicio del período comparado (mismo tamaño que la ventana). Filtros: --country --edge-location --host --path --method --status --protocol --device --os --browser --referer --asn --ip --content-type --cache-status --bot"}},
		{"analytics errors [<id>] [--include-4xx] [--compare] [--compare-start <RFC3339>]", [3]string{"Erros do site por status e rota (só 5xx; --include-4xx soma os 4xx). Aceita a janela e os filtros de analytics", "Site errors by status and path (5xx only; --include-4xx adds 4xx). Takes the analytics window and filters", "Errores del sitio por status y ruta (solo 5xx; --include-4xx suma los 4xx). Acepta la ventana y los filtros de analytics"}},
		{"analytics performance [<id>] [--compare] [--compare-start <RFC3339>]", [3]string{"Latência p50/p95/p99 na borda e no container, rotas mais lentas, por país e colo (depende do plano)", "Edge and container p50/p95/p99 latency, slowest paths, by country and edge location (depends on the plan)", "Latencia p50/p95/p99 en el borde y en el contenedor, rutas más lentas, por país y ubicación (depende del plan)"}},
		{"analytics requests [<id>] [--order asc|desc] [--limit N] [--cursor <c>]", [3]string{"Log de requisições, uma página por vez (depende do plano); a próxima página vem indicada no fim", "Request log, one page at a time (depends on the plan); the next page is shown at the end", "Registro de solicitudes, una página a la vez (depende del plan); la página siguiente se indica al final"}},
		{"start|stop [<id>]", [3]string{"Liga ou desliga a aplicação", "Start or stop the application", "Enciende o apaga la aplicación"}},
		{"restart [<id>] [--reinstall] [--force-build]", [3]string{"Reinicia a aplicação", "Restart the application", "Reinicia la aplicación"}},
		{"upload [--name --memory --main] [--auto-restart on|off]", [3]string{"Cria uma aplicação a partir desta pasta", "Create an application from this directory", "Crea una aplicación desde esta carpeta"}},
		{"commit [<id>] [--restart] [--path <folder>] [-m <message>]", [3]string{"Envia os arquivos desta pasta (alias: push, deploy). -m define a mensagem do commit; sem ela, usa o assunto do último commit git", "Upload this directory (aliases: push, deploy). -m sets the commit message; by default, the subject of the last git commit", "Sube esta carpeta (alias: push, deploy). -m define el mensaje del commit; por defecto, el asunto del último commit de git"}},
		{"config [<id>] [--ram --main --start ...] [--zero-downtime auto|on|off] [--auto-rollback on|off] [--auto-restart on|off] [--health-path <path>|--clear-health-path]", [3]string{"Altera a configuração e o comportamento do deploy: zero downtime (on), rollback automático (ambos dependem do plano), reinício automático e caminho de health check", "Change the configuration and deploy behavior: zero downtime (on), automatic rollback (both depend on the plan), automatic restart and health check path", "Cambia la configuración y el comportamiento del deploy: zero downtime (on), rollback automático (ambos dependen del plan), reinicio automático y ruta de health check"}},
		{"releases [<id>] [--page N] [--limit N]", [3]string{"Lista as versões do código, da mais nova à mais antiga, e se dá para voltar a cada uma", "List code versions, newest first, and whether each can be restored", "Lista las versiones del código, de la más nueva a la más antigua, y si se puede volver a cada una"}},
		{"releases log [<id>] <release-id>", [3]string{"Mostra o log do deploy que falhou", "Show the log of a failed deploy", "Muestra el log del deploy que falló"}},
		{"moves [<id>] [--limit N]", [3]string{"Lista as trocas de região do app (a mais recente primeiro): regiões, estado, fase, progresso e motivo. A troca é feita pelo painel", "List the app's region moves, most recent first: regions, status, phase, progress and reason. Moves are requested from the dashboard", "Lista los cambios de región de la app, el más reciente primero: regiones, estado, fase, progreso y motivo. El cambio se pide desde el panel"}},
		{"moves show [<id>] <move-id>", [3]string{"Mostra uma troca de região, com o resultado quando concluída", "Show one region move, with its result when finished", "Muestra un cambio de región, con el resultado cuando terminó"}},
		{"rollback [<id>] <release-id> [--env] [--yes]", [3]string{"Volta o código para uma versão anterior e reinicia. --env também volta as variáveis (precisa do escopo apps:envs)", "Roll the code back to a previous version and restart. --env also restores the variables (needs the apps:envs scope)", "Vuelve el código a una versión anterior y reinicia. --env también vuelve las variables (necesita el alcance apps:envs)"}},
		{"download [<id>] [-o <file>] [--workspace <id>] [--timeout <dur>]", [3]string{"Baixa o código como .zip: cria um snapshot manual (conta na cota de snapshots e aparece na lista) e baixa o arquivo; espera até 30 min o snapshot ficar pronto (--timeout muda, 0 = sem limite). A chave de API precisa de snapshots:write e snapshots:read", "Download the code as .zip: takes a manual snapshot (it counts in the snapshot quota and shows in the list) and downloads the file; waits up to 30 min for the snapshot (--timeout changes it, 0 = no limit). The API key needs snapshots:write and snapshots:read", "Descarga el código como .zip: crea un snapshot manual (cuenta en la cuota de snapshots y aparece en la lista) y descarga el archivo; espera hasta 30 min por el snapshot (--timeout lo cambia, 0 = sin límite). La clave de API necesita snapshots:write y snapshots:read"}},
		{"env list|set|remove", [3]string{"Variáveis de ambiente", "Environment variables", "Variables de entorno"}},
		{"file list|read|write|move|delete", [3]string{"Arquivos da aplicação", "Application files", "Archivos de la aplicación"}},
		{"domains list|add|update|remove|dns", [3]string{"Domínios próprios: --port, --path-prefix, --redirect-to, --redirect-status, --no-www (add), --primary (update); aceitam o id ou o domínio", "Custom domains: --port, --path-prefix, --redirect-to, --redirect-status, --no-www (add), --primary (update); accept the id or the hostname", "Dominios propios: --port, --path-prefix, --redirect-to, --redirect-status, --no-www (add), --primary (update); aceptan el id o el dominio"}},
		{"network subdomain|publish|unpublish|purge-cache", [3]string{"Subdomínio e publicação", "Subdomain and publishing", "Subdominio y publicación"}},
		{"delete [<id>] [--yes]", [3]string{"Exclui a aplicação, de forma permanente (crie um snapshot antes para guardar uma cópia)", "Delete the application, permanently (create a snapshot first to keep a copy)", "Elimina la aplicación, de forma permanente (crea un snapshot antes para guardar una copia)"}},
	},
	"image": {
		{"build --name <name> [--description <text>] [--context <folder|.zip>] [--workspace <id>]", [3]string{"Cria uma imagem Docker a partir de uma pasta (respeita .dockerignore; .env* nunca é enviado) ou de um .zip. Limite: 100 MB", "Create a Docker image from a folder (honors .dockerignore; .env* is never sent) or a .zip. Limit: 100 MB", "Crea una imagen Docker desde una carpeta (respeta .dockerignore; .env* nunca se envía) o un .zip. Límite: 100 MB"}},
		{"list [--workspace <id>]", [3]string{"Lista suas imagens", "List your images", "Lista tus imágenes"}},
		{"get <id>", [3]string{"Detalhes da imagem, versão atual e apps", "Image details, current version and apps", "Detalles de la imagen, versión actual y apps"}},
		{"update <id> [--name <name>] [--description <text>] [--workspace <id>]", [3]string{"Renomeia a imagem e/ou muda a descrição, sem buildar nada. --description vazio remove a descrição", "Rename the image and/or change its description, without building anything. An empty --description removes it", "Renombra la imagen y/o cambia la descripción, sin construir nada. --description vacío la elimina"}},
		{"rename <id> <name>", [3]string{"Atalho para update --name", "Shortcut for update --name", "Atajo para update --name"}},
		{"rebuild <id> [--context <folder|.zip>] [--from-source] [--workspace <id>]", [3]string{"Reconstrói a imagem. Sem flags, envia a pasta atual (ou a de --context) e substitui o contexto. Com --from-source, nada é enviado: usa a ponta da branch do GitHub ligada ou o contexto do último build (inclusive um que falhou, para repetir); não combina com --context. Conta no limite de deploys por hora; os apps só reiniciam com auto_update_apps ligado", "Rebuild the image. With no flags it uploads the current folder (or the --context one) and replaces the context. With --from-source nothing is uploaded: it uses the tip of the linked GitHub branch or the context of the latest build (even a failed one, to retry); it cannot be combined with --context. Counts toward the hourly deploy limit; apps only restart with auto_update_apps on", "Reconstruye la imagen. Sin flags, sube la carpeta actual (o la de --context) y reemplaza el contexto. Con --from-source no se sube nada: usa la punta de la rama de GitHub vinculada o el contexto del último build (incluso uno fallido, para reintentar); no se combina con --context. Cuenta en el límite de deploys por hora; las apps solo se reinician con auto_update_apps activado"}},
		{"logs <id> [--follow] [--version <id>]", [3]string{"Log do build, ou acompanha ao vivo", "Build log, or follow it live", "Log del build, o síguelo en vivo"}},
		{"deploy <image-id> --name <name> --ram <MB> [--web] [--port N] [--subdomain <s>] [--env K=V]", [3]string{"Cria um app a partir da imagem. --port e --subdomain só com --web", "Create an app from the image. --port and --subdomain need --web", "Crea una app desde la imagen. --port y --subdomain solo con --web"}},
		{"delete <id> [--yes]", [3]string{"Exclui a imagem e os apps criados a partir dela. Sem --yes, pede para digitar o nome", "Delete the image and the apps created from it. Without --yes, asks you to type the name", "Elimina la imagen y las apps creadas desde ella. Sin --yes, pide escribir el nombre"}},
	},
	"template": {
		{"list [--search <text>] [--category <c>] [--origin vertra|community|private] [--tag <t>] [--fits] [--sort <s>] [--page N] [--limit N] [--workspace <id>]", [3]string{"Lista o catálogo de templates (com --origin private, os seus)", "List the template catalog (with --origin private, your own)", "Lista el catálogo de plantillas (con --origin private, las tuyas)"}},
		{"info <slug|id>", [3]string{"Detalhes: serviços, perguntas, plano exigido e se cabe na sua conta", "Details: services, questions, required plan and whether it fits your account", "Detalles: servicios, preguntas, plan requerido y si cabe en tu cuenta"}},
		{"versions <slug|id>", [3]string{"Versões do template", "Template versions", "Versiones de la plantilla"}},
		{"categories", [3]string{"Categorias e quantos templates cada uma tem", "Categories and how many templates each has", "Categorías y cuántas plantillas tiene cada una"}},
		{"validate [<folder>]", [3]string{"Confere o vertracloud.template.yaml da pasta (linha de cada problema). Sai com erro se houver problema", "Check the folder's vertracloud.template.yaml (line of each issue). Exits with an error if there is one", "Revisa el vertracloud.template.yaml de la carpeta (línea de cada problema). Sale con error si hay alguno"}},
		{"deploy <slug> --name <name> [--set id=value] [--service <svc>.<name|ram|subdomain>=<v>] [--version v] [--yes] [--no-wait]", [3]string{"Usa um template: pergunta o que falta (ou use --set e --yes), acompanha o progresso e mostra as saídas (segredos aparecem só uma vez)", "Use a template: asks what is missing (or use --set and --yes), follows the progress and shows the outputs (secrets appear only once)", "Usa una plantilla: pregunta lo que falta (o usa --set y --yes), sigue el progreso y muestra las salidas (los secretos aparecen una sola vez)"}},
		{"deploy --share <link|token> --name <name> [...]", [3]string{"Usa um template recebido por link de compartilhamento", "Use a template received through a share link", "Usa una plantilla recibida por enlace para compartir"}},
		{"create [<folder>] [--workspace <id>] [--template <id>] [--changelog <text>]", [3]string{"Empacota a pasta (respeita .vertraignore ou .dockerignore; .env* nunca é enviado; até 100 MB por serviço) e cria o template privado, ou uma versão nova com --template", "Pack the folder (honors .vertraignore or .dockerignore; .env* is never sent; up to 100 MB per service) and create the private template, or a new version with --template", "Empaqueta la carpeta (respeta .vertraignore o .dockerignore; .env* nunca se envía; hasta 100 MB por servicio) y crea la plantilla privada, o una versión nueva con --template"}},
		{"share <template-id> [--mode use|full_copy] [--max-uses N] [--expires-days N]", [3]string{"Cria um link de compartilhamento; o token aparece só uma vez", "Create a share link; the token is shown only once", "Crea un enlace para compartir; el token se muestra una sola vez"}},
		{"share list <template-id>", [3]string{"Lista os links do template", "List the template's links", "Lista los enlaces de la plantilla"}},
		{"share revoke <template-id> <link-id>", [3]string{"Revoga um link", "Revoke a link", "Revoca un enlace"}},
	},
	"stack": {
		{"list [--workspace <id>]", [3]string{"Lista suas stacks", "List your stacks", "Lista tus stacks"}},
		{"get <id>", [3]string{"Detalhes: membros, ligações e template de origem", "Details: members, connections and source template", "Detalles: miembros, conexiones y plantilla de origen"}},
		{"update <id> [--check] [--set id=value] [--ram <svc>=<MB>] [--yes] [--no-wait]", [3]string{"Atualiza a stack para a última versão do template (um snapshot da stack é tirado antes). --check só mostra o que mudaria", "Update the stack to the latest template version (a stack snapshot is taken first). --check only shows what would change", "Actualiza el stack a la última versión de la plantilla (antes se toma un snapshot del stack). --check solo muestra qué cambiaría"}},
		{"rename <id> [<name>] [--description <text>]", [3]string{"Renomeia a stack e/ou muda a descrição (--description vazio remove)", "Rename the stack and/or change its description (an empty --description removes it)", "Renombra el stack y/o cambia la descripción (--description vacío la elimina)"}},
		{"delete <id> [--delete-all] [--blob keep|delete] [--yes]", [3]string{"Desfaz a stack (os membros ficam soltos) ou, com --delete-all, exclui também os membros. Sem --yes, pede para digitar o nome", "Dissolve the stack (members stay loose) or, with --delete-all, delete the members too. Without --yes, asks you to type the name", "Deshace el stack (los miembros quedan sueltos) o, con --delete-all, elimina también los miembros. Sin --yes, pide escribir el nombre"}},
	},
	"db": {
		{"list [--workspace <id>] [--filter k=v]", [3]string{"Lista seus bancos de dados", "List your databases", "Lista tus bases de datos"}},
		{"create --type <postgres|mongo|redis|mysql> [--version <linha>]", [3]string{"Cria um banco de dados. Sem --version, usa a versão recomendada", "Create a database. Without --version, the recommended one is used", "Crea una base de datos. Sin --version, se usa la recomendada"}},
		{"versions", [3]string{"Versões disponíveis por tipo de banco", "Available versions per database type", "Versiones disponibles por tipo de base de datos"}},
		{"info [<id>]", [3]string{"Detalhes e conexão", "Details and connection", "Detalles y conexión"}},
		{"status [<id>|--all]", [3]string{"CPU, memória e armazenamento", "CPU, memory and storage", "CPU, memoria y almacenamiento"}},
		{"metrics [<id>]", [3]string{"Histórico de uso", "Usage history", "Historial de uso"}},
		{"start|stop [<id>]", [3]string{"Liga ou desliga o banco", "Start or stop the database", "Enciende o apaga la base de datos"}},
		{"update [<id>] [flags]", [3]string{"Altera nome, memória ou descrição", "Change name, memory or description", "Cambia nombre, memoria o descripción"}},
		{"moves [<id>] [--limit N]", [3]string{"Lista as trocas de região do banco (a mais recente primeiro). A troca é feita pelo painel", "List the database's region moves, most recent first. Moves are requested from the dashboard", "Lista los cambios de región de la base, el más reciente primero. El cambio se pide desde el panel"}},
		{"moves show [<id>] <move-id>", [3]string{"Mostra uma troca de região, com o resultado quando concluída", "Show one region move, with its result when finished", "Muestra un cambio de región, con el resultado cuando terminó"}},
		{"credentials certificate|reset <target>", [3]string{"Certificado e redefinição de credenciais", "Certificate and credential reset", "Certificado y restablecimiento de credenciales"}},
		{"reset [<id>] [--yes]", [3]string{"Apaga todos os dados do banco, de forma permanente (crie um snapshot antes para guardar uma cópia)", "Erase all database data, permanently (create a snapshot first to keep a copy)", "Borra todos los datos de la base, de forma permanente (crea un snapshot antes para guardar una copia)"}},
		{"delete [<id>] [--yes]", [3]string{"Exclui o banco de dados, de forma permanente (crie um snapshot antes para guardar uma cópia)", "Delete the database, permanently (create a snapshot first to keep a copy)", "Elimina la base de datos, de forma permanente (crea un snapshot antes para guardar una copia)"}},
	},
	"workspace": {
		{"list", [3]string{"Lista seus workspaces", "List your workspaces", "Lista tus espacios de trabajo"}},
		{"create <name>", [3]string{"Cria um workspace", "Create a workspace", "Crea un espacio de trabajo"}},
		{"info <id>", [3]string{"Detalhes, recursos e funções", "Details, resources and roles", "Detalles, recursos y roles"}},
		{"update <id> [flags]", [3]string{"Altera nome ou descrição", "Change name or description", "Cambia nombre o descripción"}},
		{"invite list|revoke <id> ...", [3]string{"Convites pendentes do workspace", "Pending workspace invites", "Invitaciones pendientes del espacio"}},
		{"invite preview|accept|decline <token>", [3]string{"Vê, aceita ou recusa um convite recebido", "View, accept or decline an invite you received", "Ve, acepta o rechaza una invitación recibida"}},
		{"action-request list|create <id> ...", [3]string{"Pedidos de ação para quem tem a permissão", "Action requests for members with the permission", "Solicitudes de acción para quien tiene el permiso"}},
		{"member <id> list|remove", [3]string{"Membros do workspace", "Workspace members", "Miembros del espacio"}},
		{"role <id> ...", [3]string{"Funções e permissões", "Roles and permissions", "Roles y permisos"}},
		{"delete <id> [--yes]", [3]string{"Exclui o workspace", "Delete the workspace", "Elimina el espacio de trabajo"}},
	},
	"snapshot": {
		{"list [<resource-id>] [--db] [--workspace <id>]", [3]string{"Lista snapshots de uma aplicação ou banco", "List snapshots of an application or database", "Lista snapshots de una aplicación o base de datos"}},
		{"create [<resource-id>] [--db] [--workspace <id>] [--timeout <dur>]", [3]string{"Cria um snapshot agora (mostra o progresso; espera até 30 min, --timeout muda, 0 = sem limite)", "Create a snapshot now (shows progress; waits up to 30 min, --timeout changes it, 0 = no limit)", "Crea un snapshot ahora (muestra el progreso; espera hasta 30 min, --timeout lo cambia, 0 = sin límite)"}},
		{"download <resource-id> <snapshot-id> [--db] [--workspace <id>]", [3]string{"Baixa um snapshot", "Download a snapshot", "Descarga un snapshot"}},
		{"restore <resource-id> <snapshot-id> [--workspace <id>] [--to <id>] [--no-wait] [--timeout <dur>]", [3]string{"Restaura um snapshot e substitui os dados atuais (crie um snapshot antes para guardar uma cópia; vira um job; acompanha com o progresso até o fim, até 30 min por padrão, --timeout muda, 0 = sem limite; --no-wait só devolve o job)", "Restore a snapshot and replace the current data (create a snapshot first to keep a copy; it runs as a job; follows it with its progress to the end, up to 30 min by default, --timeout changes it, 0 = no limit; --no-wait only returns the job)", "Restaura un snapshot y reemplaza los datos actuales (crea un snapshot antes para guardar una copia; corre como un job; lo sigue con su progreso hasta el final, hasta 30 min por defecto, --timeout lo cambia, 0 = sin límite; --no-wait solo devuelve el job)"}},
		{"jobs <resource-id> [--db] [--kind snapshot|restore]", [3]string{"Lista os jobs de snapshot e restauração de um recurso", "List the snapshot and restore jobs of a resource", "Lista los jobs de snapshot y restauración de un recurso"}},
		{"job <resource-id> <job-id> [--db] [--wait] [--timeout <dur>]", [3]string{"Mostra um job de snapshot ou restauração (--wait espera terminar, com o progresso)", "Show a snapshot or restore job (--wait waits for it to end, with its progress)", "Muestra un job de snapshot o restauración (--wait espera a que termine, con su progreso)"}},
	},
	"folder": {
		{"list", [3]string{"Lista suas pastas", "List your folders", "Lista tus carpetas"}},
		{"create <name>", [3]string{"Cria uma pasta", "Create a folder", "Crea una carpeta"}},
		{"update <id> [flags]", [3]string{"Renomeia ou muda a cor", "Rename or recolor", "Renombra o cambia el color"}},
		{"delete <id> [--yes]", [3]string{"Exclui a pasta", "Delete the folder", "Elimina la carpeta"}},
	},
	"blob": {
		{"ls [prefix] [--limit n]", [3]string{"Lista arquivos e pastas", "List files and folders", "Lista archivos y carpetas"}},
		{"put <file> [path] [--public] [--overwrite | --rename]", [3]string{"Envia um arquivo, com barra de progresso (--rename: nome ocupado vira nome-1)", "Upload a file, with a progress bar (--rename: a taken name becomes name-1)", "Sube un archivo, con barra de progreso (--rename: un nombre ocupado pasa a nombre-1)"}},
		{"get <id|path> [destination]", [3]string{"Baixa um arquivo por link temporário", "Download a file through a temporary link", "Descarga un archivo con un enlace temporal"}},
		{"rm <id>...", [3]string{"Apaga um ou mais arquivos", "Delete one or more files", "Borra uno o más archivos"}},
		{"link <id> [--expires 600]", [3]string{"Cria um link temporário de download", "Create a temporary download link", "Crea un enlace temporal de descarga"}},
		{"stats", [3]string{"Uso e limites do Blob", "Blob usage and limits", "Uso y límites de Blob"}},
	},
	"favorite": {
		{"list", [3]string{"Lista seus favoritos", "List your favorites", "Lista tus favoritos"}},
		{"add <app|db> <id>", [3]string{"Adiciona aos favoritos", "Add to favorites", "Añade a favoritos"}},
		{"remove <app|db> <id>", [3]string{"Remove dos favoritos", "Remove from favorites", "Quita de favoritos"}},
	},
}

var groupAliases = map[string]string{"apps": "app", "images": "image", "templates": "template", "stacks": "stack", "database": "db", "ws": "workspace", "snapshots": "snapshot", "fav": "favorite"}

func printHelp(out io.Writer, args []string, locale string) {
	var words []string
	for _, arg := range args {
		if arg != "--help" && arg != "-h" && arg != "help" && !strings.HasPrefix(arg, "-") {
			words = append(words, arg)
		}
	}
	i := map[string]int{"pt": 0, "en": 1, "es": 2}[locale]
	label := func(pt, en, es string) string { return [3]string{pt, en, es}[i] }
	heading := func(title string) { fmt.Fprintf(out, "\n%s\n", ui.Bold(strings.ToUpper(title))) }
	list := func(prefix string, entries []helpEntry) {
		width := 0
		for _, e := range entries {
			width = max(width, len(prefix+e.use))
		}
		for _, e := range entries {
			fmt.Fprintf(out, "  %s%s  %s\n", ui.Cyan(prefix+e.use), strings.Repeat(" ", width-len(prefix+e.use)), e.desc[i])
		}
	}
	if child := map[string]string{"deploy": "commit", "push": "commit", "commit": "commit", "upload": "upload", "logs": "logs"}[firstOf(words)]; child != "" {
		words = []string{"app", child}
	}
	group := ""
	if len(words) > 0 {
		group = words[0]
		if alias := groupAliases[group]; alias != "" {
			group = alias
		}
	}
	entries, isGroup := groupHelp[group]
	switch {
	case isGroup && len(words) > 1:
		for _, e := range entries {
			for _, name := range strings.Split(strings.Fields(e.use)[0], "|") {
				if name == words[1] {
					heading(label("Uso", "Usage", "Uso"))
					fmt.Fprintf(out, "  vertra %s %s\n\n  %s\n", group, e.use, e.desc[i])
					printGlobalFlags(out, locale, heading)
					return
				}
			}
		}
		fallthrough
	case isGroup:
		heading(label("Uso", "Usage", "Uso"))
		fmt.Fprintf(out, "  vertra %s <%s> [flags]\n", group, label("comando", "command", "comando"))
		heading(label("Comandos", "Commands", "Comandos"))
		list("", entries)
	default:
		fmt.Fprintf(out, "%s %s\n", ui.Bold(label("CLI da Vertra Cloud", "Vertra Cloud CLI", "CLI de Vertra Cloud")), ui.Dim(version))
		heading(label("Uso", "Usage", "Uso"))
		fmt.Fprintf(out, "  vertra <%s> [flags]\n", label("comando", "command", "comando"))
		for _, section := range topHelp {
			heading(section.title[i])
			list("", section.entries)
		}
	}
	printGlobalFlags(out, locale, heading)
	fmt.Fprintf(out, "\n%s\n", ui.Dim(label("Use \"vertra <comando> --help\" para ver os detalhes de um comando.", "Run \"vertra <command> --help\" for details on a command.", "Usa \"vertra <comando> --help\" para ver los detalles de un comando.")))
}

func firstOf(words []string) string {
	if len(words) == 0 {
		return ""
	}
	return words[0]
}

func printGlobalFlags(out io.Writer, locale string, heading func(string)) {
	i := map[string]int{"pt": 0, "en": 1, "es": 2}[locale]
	heading([3]string{"Flags globais", "Global flags", "Flags globales"}[i])
	for _, flag := range [][4]string{
		{"--json", "Saída em JSON para scripts", "JSON output for scripts", "Salida JSON para scripts"},
		{"--lang <pt|en|es>", "Idioma desta execução", "Language for this run", "Idioma de esta ejecución"},
		{"-y, --yes", "Confirma ações destrutivas", "Confirm destructive actions", "Confirma acciones destructivas"},
		{"-h, --help", "Mostra a ajuda", "Show help", "Muestra la ayuda"},
	} {
		fmt.Fprintf(out, "  %s%s  %s\n", ui.Cyan(flag[0]), strings.Repeat(" ", 17-len(flag[0])), flag[i+1])
	}
}

func loginPrompt(locale string) string {
	if locale == "pt" {
		return "Token da API: "
	}
	if locale == "es" {
		return "Token de API: "
	}
	return "API token: "
}
func linkPickerLabel(locale string) string {
	if locale == "pt" {
		return "Selecione uma aplicação para vincular:"
	}
	if locale == "es" {
		return "Selecciona una aplicación para vincular:"
	}
	return "Select an application to link:"
}
func loginRequired(locale string) string {
	if locale == "pt" {
		return "o token da API é obrigatório"
	}
	if locale == "es" {
		return "el token de API es obligatorio"
	}
	return "API token is required"
}
func cancelled(locale string) string {
	if locale == "pt" {
		return "Operação cancelada."
	}
	if locale == "es" {
		return "Operación cancelada."
	}
	return "Operation cancelled."
}

func hasYes(args []string) bool {
	for _, arg := range args {
		if arg == "--yes" || arg == "-y" {
			return true
		}
	}
	return false
}

func destructivePath(args []string, locale string) (bool, string) {
	if len(args) < 2 {
		return false, ""
	}
	group, action := strings.ToLower(args[0]), strings.ToLower(args[1])
	if group == "apps" {
		group = "app"
	}
	if group == "database" {
		group = "db"
	}
	index := 2
	if group == "app" && action == "env" && len(args) > 2 {
		if sub := strings.ToLower(args[2]); sub == "remove" || sub == "delete" || sub == "unset" {
			action, index = "env remove", 3
		}
	}
	if group == "app" && action == "file" && len(args) > 2 {
		action = "file " + args[2]
		index = 3
	}
	if group == "app" && (action == "network" || action == "domains") && len(args) > 2 {
		sub := args[2]
		if action == "domains" && (sub == "rm" || sub == "delete") {
			sub = "remove"
		}
		action = action + " " + sub
		index = 3
	}
	if group == "db" && action == "credentials" && len(args) > 2 {
		action = "credentials " + args[2]
		index = 3
	}
	if group == "workspace" && (action == "invite" || action == "role" || action == "member" || action == "action-request") && len(args) > 2 {
		action = action + " " + args[2]
		index = 3
	}
	allowed := map[string]bool{
		"app delete": true, "app file delete": true, "app network unpublish": true, "app domains remove": true, "app network purge-cache": true,
		"db delete": true, "db reset": true, "db credentials reset": true,
		"workspace delete": true, "workspace invite revoke": true, "workspace invite decline": true, "workspace role delete": true, "workspace member remove": true,
		"snapshot restore": true, "folder delete": true, "blob rm": true,
		"app stop": true, "db stop": true, "app env remove": true,
	}
	path := group + " " + action
	if !allowed[path] {
		return false, ""
	}
	if path == "app stop" || path == "db stop" || path == "app env remove" {
		return true, lifecycleLabel(path, args[index:], locale)
	}
	label := map[string]map[string]string{
		"pt": {"app delete": "Excluir aplicação " + strings.Join(args[index:], " ") + "? É permanente; para guardar uma cópia, crie um snapshot antes (vertra snapshot create).", "app file delete": "Excluir arquivo " + strings.Join(args[index:], " ") + "?", "app network unpublish": "Despublicar aplicação?", "app domains remove": "Remover domínio " + strings.Join(args[index:], " ") + "?", "app network purge-cache": "Limpar o cache da CDN?", "db delete": "Excluir banco de dados? É permanente; para guardar uma cópia, crie um snapshot antes (vertra snapshot create --db).", "db reset": "Redefinir banco de dados? Todos os dados serão apagados de forma permanente; para guardar uma cópia, crie um snapshot antes (vertra snapshot create --db).", "db credentials reset": "Redefinir credenciais?", "workspace delete": "Excluir workspace?", "workspace invite revoke": "Revogar convite?", "workspace invite decline": "Recusar convite?", "workspace role delete": "Excluir função?", "workspace member remove": "Remover membro?", "snapshot restore": "Restaurar snapshot " + strings.Join(args[index:], " ") + "? Os dados atuais serão substituídos; para guardar uma cópia, crie um snapshot antes (vertra snapshot create).", "folder delete": "Excluir pasta " + strings.Join(args[index:], " ") + "?", "blob rm": "Excluir arquivos do Blob?"},
		"es": {"app delete": "¿Eliminar aplicación " + strings.Join(args[index:], " ") + "? Es permanente; para guardar una copia, crea un snapshot antes (vertra snapshot create).", "app file delete": "¿Eliminar archivo " + strings.Join(args[index:], " ") + "?", "app network unpublish": "¿Despublicar aplicación?", "app domains remove": "¿Eliminar dominio " + strings.Join(args[index:], " ") + "?", "app network purge-cache": "¿Limpiar la caché CDN?", "db delete": "¿Eliminar base de datos? Es permanente; para guardar una copia, crea un snapshot antes (vertra snapshot create --db).", "db reset": "¿Restablecer base de datos? Todos los datos se borrarán de forma permanente; para guardar una copia, crea un snapshot antes (vertra snapshot create --db).", "db credentials reset": "¿Restablecer credenciales?", "workspace delete": "¿Eliminar espacio de trabajo?", "workspace invite revoke": "¿Revocar invitación?", "workspace invite decline": "¿Rechazar invitación?", "workspace role delete": "¿Eliminar rol?", "workspace member remove": "¿Eliminar miembro?", "snapshot restore": "¿Restaurar snapshot " + strings.Join(args[index:], " ") + "? Los datos actuales se reemplazarán; para guardar una copia, crea un snapshot antes (vertra snapshot create).", "folder delete": "¿Eliminar carpeta " + strings.Join(args[index:], " ") + "?", "blob rm": "¿Eliminar archivos de Blob?"},
		"en": {"app delete": "Delete application " + strings.Join(args[index:], " ") + "? This is permanent; to keep a copy, create a snapshot first (vertra snapshot create).", "app file delete": "Delete file " + strings.Join(args[index:], " ") + "?", "app network unpublish": "Unpublish application?", "app domains remove": "Remove domain " + strings.Join(args[index:], " ") + "?", "app network purge-cache": "Purge CDN cache?", "db delete": "Delete database? This is permanent; to keep a copy, create a snapshot first (vertra snapshot create --db).", "db reset": "Reset database? All its data will be erased permanently; to keep a copy, create a snapshot first (vertra snapshot create --db).", "db credentials reset": "Reset database credentials?", "workspace delete": "Delete workspace?", "workspace invite revoke": "Revoke invitation?", "workspace invite decline": "Decline invitation?", "workspace role delete": "Delete role?", "workspace member remove": "Remove member?", "snapshot restore": "Restore snapshot " + strings.Join(args[index:], " ") + "? The current data will be replaced; to keep a copy, create a snapshot first (vertra snapshot create).", "folder delete": "Delete folder " + strings.Join(args[index:], " ") + "?", "blob rm": "Delete Blob Storage files?"},
	}[locale][path]
	return true, label
}

func lifecycleLabel(path string, rest []string, locale string) string {
	var target string
	var keys []string
	for i := 0; i < len(rest); i++ {
		arg := rest[i]
		switch {
		case arg == "--yes" || arg == "-y":
		case arg == "--app" && i+1 < len(rest):
			i++
			target = rest[i]
		case strings.HasPrefix(arg, "--app="):
			target = strings.TrimPrefix(arg, "--app=")
		default:
			keys = append(keys, arg)
		}
	}
	if path != "app env remove" {
		if len(keys) > 0 {
			target = keys[0]
		}
	} else if target == "" && len(keys) > 1 && !linkedProject() {
		target, keys = keys[0], keys[1:]
	}
	withTarget := func(format string) string {
		if target == "" {
			return strings.Replace(format, " %s", "", 1)
		}
		return fmt.Sprintf(format, target)
	}
	switch path {
	case "app stop":
		return withTarget(map[string]string{"pt": "Parar aplicação %s?", "es": "¿Detener aplicación %s?", "en": "Stop application %s?"}[locale])
	case "db stop":
		return withTarget(map[string]string{"pt": "Parar banco de dados %s?", "es": "¿Detener base de datos %s?", "en": "Stop database %s?"}[locale])
	}
	names := strings.Join(keys, ", ")
	format := map[string]string{"pt": "Remover variável %s da aplicação %s?", "es": "¿Eliminar variable %s de la aplicación %s?", "en": "Remove variable %s from application %s?"}[locale]
	if target == "" {
		format = map[string]string{"pt": "Remover variável %s da aplicação vinculada?", "es": "¿Eliminar variable %s de la aplicación vinculada?", "en": "Remove variable %s from the linked application?"}[locale]
		return fmt.Sprintf(format, names)
	}
	return fmt.Sprintf(format, names, target)
}

func linkedProject() bool {
	cwd, err := os.Getwd()
	if err != nil {
		return false
	}
	cfg, err := local.ReadProject(cwd)
	return err == nil && cfg != nil && strings.TrimSpace(cfg["ID"]) != ""
}

func fail(out io.Writer, jsonMode bool, code string, err error) int {
	var apiErr *rest.APIError
	message := ui.Plain(err.Error()) // server text: never raw to the terminal
	if errors.As(err, &apiErr) {
		code = apiErr.Code
		message = ui.Plain(apiErr.Message) + " " + ui.Dim("("+ui.Plain(apiErr.Code)+")")
		switch apiErr.Code {
		case "INVALID_DATABASE_VERSION":
			message = ui.Text("db_version_invalid") + " " + ui.Dim("("+apiErr.Code+")")
		case "SNAPSHOT_VERSION_NEWER":
			message = ui.Text("db_version_older") + " " + ui.Dim("("+apiErr.Code+")")
		}
		if apiErr.Code == "APP_SHIELD_COOLDOWN" {
			message = ui.Text("shield_blocked")
			if until := apiErr.Until(); until != nil {
				message += " " + ui.Dim("("+fmt.Sprintf(ui.Text("shield_until"), until.Local().Format("15:04"))+")")
			}
		}
	}
	if jsonMode {
		_ = json.NewEncoder(out).Encode(map[string]any{"error": map[string]string{"code": code, "message": err.Error()}})
		return 1
	}
	hint := errorHint(code, apiErr)
	if analyticsMessage, analyticsHint, ok := analyticsFailure(err, apiErr); ok {
		message, hint = analyticsMessage, analyticsHint
	}
	if snapshotMessage, snapshotHint, ok := snapshotFailure(err, apiErr); ok {
		message, hint = snapshotMessage, snapshotHint
	}
	ui.Failure(out, message, hint)
	return 1
}

func errorHint(code string, apiErr *rest.APIError) string {
	switch {
	case code == "NOT_AUTHENTICATED" || (apiErr != nil && apiErr.IsAuthenticationError()):
		return localizedHint("auth")
	case apiErr != nil && apiErr.IsPermissionError():
		return localizedHint("permission")
	case code == "APP_SHIELD_COOLDOWN":
		return ui.Text("shield_ram_hint")
	case strings.HasPrefix(code, "unknown") || code == "COMMAND_FAILED" && apiErr == nil:
		return localizedHint("help")
	}
	return ""
}

func localizedHint(kind string) string {
	hints := map[string]map[string]string{
		"auth":       {"pt": "Faça login com: vertra auth login", "en": "Sign in with: vertra auth login", "es": "Inicia sesión con: vertra auth login"},
		"permission": {"pt": "Sua chave não tem permissão para isso. Confira os escopos no painel.", "en": "Your key lacks permission for this. Check its scopes in the dashboard.", "es": "Tu clave no tiene permiso para esto. Revisa sus alcances en el panel."},
		"help":       {"pt": "Veja os comandos com: vertra --help", "en": "See available commands with: vertra --help", "es": "Mira los comandos con: vertra --help"},
	}
	return hints[kind][ui.Locale]
}
