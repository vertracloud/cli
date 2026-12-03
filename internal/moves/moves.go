package moves

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/vertracloud/cli/internal/ui"
	"github.com/vertracloud/sdk-api-go/rest"
	"github.com/vertracloud/sdk-api-go/vertracloud"
)

var messages = map[string][3]string{
	"empty":    {"Nenhuma troca de região.", "No region moves.", "Ningún cambio de región."},
	"id":       {"ID", "ID", "ID"},
	"route":    {"REGIÃO", "REGION", "REGIÓN"},
	"status":   {"ESTADO", "STATUS", "ESTADO"},
	"phase":    {"FASE", "PHASE", "FASE"},
	"progress": {"PROGRESSO", "PROGRESS", "PROGRESO"},
	"created":  {"CRIADA EM", "CREATED", "CREADO EL"},
	"reason":   {"Motivo", "Reason", "Motivo"},
	"started":  {"Iniciada em", "Started", "Iniciado el"},
	"finished": {"Terminou em", "Finished", "Terminó el"},
	"downtime": {"Fora do ar", "Downtime", "Fuera de servicio"},
	"origin":   {"Pedida por", "Requested by", "Pedido por"},
	"eta":      {"faltam ~%s", "~%s left", "faltan ~%s"},
	"address":  {"Novo endereço", "New address", "Nueva dirección"},
	"host":     {"Novo host", "New host", "Nuevo host"},
	"vars":     {"Variáveis suas com o host antigo", "Your variables with the old host", "Tus variables con el host antiguo"},
	"restart":  {"Apps para reiniciar", "Apps to restart", "Apps para reiniciar"},
	"region":   {"Região", "Region", "Región"},
	"user":     {"você", "you", "tú"},
	"platform": {"nossa equipe", "our team", "nuestro equipo"},
	"inside":   {"dentro da região", "inside the region", "dentro de la región"},

	"status_queued":      {"na fila", "queued", "en cola"},
	"status_running":     {"em andamento", "running", "en curso"},
	"status_ready":       {"concluída", "ready", "lista"},
	"status_rolled_back": {"desfeita", "rolled back", "revertida"},
	"status_failed":      {"falhou", "failed", "falló"},
	"status_canceled":    {"cancelada", "canceled", "cancelada"},

	"phase_queued":       {"na fila", "queued", "en cola"},
	"phase_stopping":     {"parando", "stopping", "deteniendo"},
	"phase_copying":      {"copiando dados", "copying data", "copiando datos"},
	"phase_preparing":    {"preparando", "preparing", "preparando"},
	"phase_restoring":    {"restaurando", "restoring", "restaurando"},
	"phase_switching":    {"trocando de região", "switching region", "cambiando de región"},
	"phase_starting":     {"iniciando", "starting", "iniciando"},
	"phase_cleaning":     {"limpando", "cleaning up", "limpiando"},
	"phase_rolling_back": {"desfazendo", "rolling back", "revirtiendo"},

	"reason_MOVE_FAILED":              {"A troca falhou.", "The move failed.", "El cambio falló."},
	"reason_MOVE_TARGET_UNAVAILABLE":  {"A região de destino não está disponível.", "The target region is not available.", "La región de destino no está disponible."},
	"reason_MOVE_START_FAILED":        {"Não foi possível iniciar no destino.", "It could not start in the target region.", "No se pudo iniciar en el destino."},
	"reason_MOVE_TIMEOUT":             {"A troca demorou demais.", "The move took too long.", "El cambio tardó demasiado."},
	"reason_MOVE_STOPPED_AT_TARGET":   {"A troca terminou, mas o recurso ficou parado no destino.", "The move finished, but the resource was left stopped in the target region.", "El cambio terminó, pero el recurso quedó detenido en el destino."},
	"reason_SNAPSHOT_TOO_LARGE":       {"O conteúdo é grande demais para ser copiado.", "The content is too large to copy.", "El contenido es demasiado grande para copiarlo."},
	"reason_SNAPSHOT_EXCEEDS_STORAGE": {"Os dados não cabem no armazenamento do destino.", "The data does not fit the target storage.", "Los datos no caben en el almacenamiento del destino."},
	"reason_SNAPSHOT_CORRUPTED":       {"A cópia dos dados está corrompida.", "The data copy is corrupted.", "La copia de los datos está corrupta."},

	"err_move_not_found": {"Troca não encontrada para este recurso.", "Move not found for this resource.", "Cambio no encontrado para este recurso."},
	"limit":              {"--limit deve estar entre 1 e 20", "--limit must be between 1 and 20", "--limit debe estar entre 1 y 20"},
}

func t(key string) string {
	i := map[string]int{"pt": 0, "en": 1, "es": 2}[ui.Locale]
	return messages[key][i]
}

func lookup(prefix, value string) string {
	if m, ok := messages[prefix+value]; ok {
		return m[map[string]int{"pt": 0, "en": 1, "es": 2}[ui.Locale]]
	}
	return ui.Plain(value)
}

// Reason is the short text of a move failure reason; an unknown code is shown as it came.
func Reason(code string) string { return lookup("reason_", code) }

func route(m vertracloud.ResourceMove) string {
	from, to := ui.Plain(string(m.FromRegion)), ui.Plain(string(m.ToRegion))
	if from == to {
		return from + " (" + t("inside") + ")"
	}
	return from + " → " + to
}

func progress(m vertracloud.ResourceMove) string {
	p := m.Progress
	if p == nil {
		return "-"
	}
	out := fmt.Sprintf("%.0f%%", p.Percent)
	if p.DoneBytes != nil && p.TotalBytes != nil {
		out += fmt.Sprintf(" (%s / %s)", ui.FormatBytes(*p.DoneBytes), ui.FormatBytes(*p.TotalBytes))
	}
	if p.ETASeconds != nil && *p.ETASeconds > 0 {
		out += " · " + fmt.Sprintf(t("eta"), (time.Duration(*p.ETASeconds)*time.Second).String())
	}
	return out
}

func status(m vertracloud.ResourceMove) string {
	word := lookup("status_", string(m.Status))
	switch m.Status {
	case vertracloud.ResourceMoveStatusReady:
		return ui.Green(word)
	case vertracloud.ResourceMoveStatusFailed:
		return ui.Red(word)
	case vertracloud.ResourceMoveStatusRolledBack:
		return ui.Yellow(word)
	}
	return word
}

func phase(m vertracloud.ResourceMove) string {
	if m.Status.Done() {
		return "-"
	}
	return lookup("phase_", string(m.Phase))
}

func when(ts time.Time) string { return ts.Local().Format("2006-01-02 15:04") }

// ListText is the table of moves, most recent first.
func ListText(list []vertracloud.ResourceMove) string {
	if len(list) == 0 {
		return ui.Dim(t("empty"))
	}
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", t("id"), t("route"), t("status"), t("phase"), t("progress"), t("created"))
	for _, m := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", ui.Plain(m.ID), route(m), statusPlain(m), phase(m), progress(m), when(m.CreatedAt))
	}
	_ = w.Flush()
	return strings.TrimRight(b.String(), "\n")
}

// statusPlain avoids color codes inside tabwriter cells, which would break the column widths.
func statusPlain(m vertracloud.ResourceMove) string { return lookup("status_", string(m.Status)) }

// DetailText is one move with its reason and result.
func DetailText(m vertracloud.ResourceMove) string {
	var lines []string
	add := func(label, value string) { lines = append(lines, ui.Dim(label)+": "+value) }
	add(t("id"), ui.Plain(m.ID))
	add(t("region"), route(m))
	add(t("status"), status(m))
	if !m.Status.Done() {
		add(t("phase"), phase(m))
		if m.Progress != nil {
			add(t("progress"), progress(m))
		}
	}
	if m.Origin == vertracloud.ResourceMoveOriginPlatform {
		add(t("origin"), t("platform"))
	} else {
		add(t("origin"), t("user"))
	}
	if m.Reason != "" {
		add(t("reason"), Reason(m.Reason)+" "+ui.Dim("("+ui.Plain(m.Reason)+")"))
	}
	add(t("created"), when(m.CreatedAt))
	if m.StartedAt != nil {
		add(t("started"), when(*m.StartedAt))
	}
	if m.FinishedAt != nil {
		add(t("finished"), when(*m.FinishedAt))
	}
	if m.DowntimeSeconds != nil {
		add(t("downtime"), (time.Duration(*m.DowntimeSeconds * float64(time.Second))).Round(time.Second).String())
	}
	if r := m.Result; r != nil {
		if r.Address != "" {
			add(t("address"), ui.Plain(r.Address))
		}
		if r.Host != "" {
			add(t("host"), fmt.Sprintf("%s:%d", ui.Plain(r.Host), r.Port))
		}
		for _, v := range r.ClientVariablesWithOldHost {
			add(t("vars"), ui.Plain(v.AppID)+" "+ui.Plain(v.Key))
		}
		if len(r.AppsToRestart) > 0 {
			ids := make([]string, len(r.AppsToRestart))
			for i, id := range r.AppsToRestart {
				ids[i] = ui.Plain(id)
			}
			add(t("restart"), strings.Join(ids, ", "))
		}
	}
	return strings.Join(lines, "\n")
}

// List reads the moves of a resource. limit 0 uses the API default (5).
func List(ctx context.Context, svc vertracloud.ResourceMovesService, id string, limit int) (any, error) {
	if limit < 0 || limit > 20 {
		return nil, errors.New(t("limit"))
	}
	list, err := svc.List(ctx, id, &vertracloud.ResourceMovesParams{Limit: limit})
	if err != nil {
		return nil, err
	}
	if list == nil {
		list = []vertracloud.ResourceMove{}
	}
	return ui.Presentation{JSON: list, Human: ListText(list)}, nil
}

// Show reads one move of a resource.
func Show(ctx context.Context, svc vertracloud.ResourceMovesService, id, moveID string) (any, error) {
	m, err := svc.Get(ctx, id, moveID)
	if err != nil {
		var apiErr *rest.APIError
		if errors.As(err, &apiErr) && apiErr.Code == vertracloud.ErrCodeMoveNotFound {
			c := *apiErr
			c.Message = t("err_move_not_found")
			return nil, &c
		}
		return nil, err
	}
	return ui.Presentation{JSON: m, Human: DetailText(m)}, nil
}
