package chat

import (
	"encoding/json"
	"errors"
	"github.com/Aanuar2323/tasky/apps/api-go/internal/llm"
)

const errorLabelsJSON = "{\"unauthorized\":{\"title\":\"API key inválida\",\"hint\":\"Revisá que la clave esté bien pegada en el selector de modelos.\"},\"payment_required\":{\"title\":\"Sin créditos\",\"hint\":\"Cargá créditos en tu proveedor o elegí un modelo gratuito.\"},\"forbidden\":{\"title\":\"Acceso denegado\",\"hint\":\"El proveedor rechazó la solicitud. Verificá los permisos de tu clave.\"},\"moderation\":{\"title\":\"Contenido bloqueado\",\"hint\":\"El proveedor marcó el mensaje por moderación. Reformulalo.\"},\"rate_limited\":{\"title\":\"Límite de peticiones\",\"hint\":\"Demasiadas solicitudes seguidas. Esperá unos segundos o cambiá de modelo.\"},\"payload_too_large\":{\"title\":\"Solicitud muy grande\",\"hint\":\"Quitá adjuntos grandes o abrí un chat nuevo.\"},\"context_length\":{\"title\":\"Conversación demasiado larga\",\"hint\":\"Abrí un chat nuevo o quitá adjuntos: el modelo no admite tanto contexto.\"},\"unavailable\":{\"title\":\"Servicio saturado\",\"hint\":\"El proveedor está al máximo. Probá otro modelo.\"},\"server_error\":{\"title\":\"Falla del proveedor\",\"hint\":\"El servidor de inferencia falló temporalmente. Reintentá.\"},\"bad_gateway\":{\"title\":\"Pasarela caída\",\"hint\":\"Error intermitente del proveedor. Reintentá.\"},\"timeout\":{\"title\":\"Tiempo de espera agotado\",\"hint\":\"El modelo tardó demasiado. Reintentá o probá un modelo más rápido.\"},\"network\":{\"title\":\"Sin conexión\",\"hint\":\"No se pudo contactar al proveedor. Verificá tu conexión.\"},\"model_not_found\":{\"title\":\"Modelo no disponible\",\"hint\":\"El proveedor no reconoce este modelo. Elegí otro en el selector.\"},\"data_policy\":{\"title\":\"Modelo bloqueado por privacidad\",\"hint\":\"Habilitá los modelos gratuitos en openrouter.ai/settings/privacy o elegí otro modelo.\"},\"tools_unsupported\":{\"title\":\"Modelo sin herramientas\",\"hint\":\"Este modelo no admite herramientas. Reintentá: Tasky usará el modo compatible.\"},\"bad_request\":{\"title\":\"Solicitud rechazada\",\"hint\":\"El modelo no aceptó la solicitud. Probá con otro modelo.\"},\"unprocessable\":{\"title\":\"Solicitud rechazada\",\"hint\":\"El modelo no aceptó la solicitud. Probá con otro modelo.\"},\"not_found\":{\"title\":\"Recurso no encontrado\",\"hint\":\"Verificá la URL del proveedor y el modelo elegido.\"},\"empty_response\":{\"title\":\"Respuesta vacía\",\"hint\":\"El modelo no devolvió texto. Reintentá o elegí otro modelo.\"},\"not_configured\":{\"title\":\"Falta configurar la IA\",\"hint\":\"Agregá una API key en el selector de modelos.\"},\"invalid_reasoning\":{\"title\":\"Razonamiento no disponible\",\"hint\":\"Elegí otro nivel o Automático desde el selector junto a Enviar.\"},\"aborted\":{\"title\":\"Respuesta detenida\",\"hint\":\"\"},\"unknown\":{\"title\":\"Error inesperado\",\"hint\":\"Algo salió mal. Reintentá o cambiá de modelo.\"},\"chatgpt_not_signed_in\":{\"title\":\"Sesión de ChatGPT requerida\",\"hint\":\"Iniciá sesión con ChatGPT desde el selector de modelos.\",\"action\":\"signin\"},\"chatgpt_reauth_required\":{\"title\":\"Sesión de ChatGPT vencida\",\"hint\":\"Volvé a iniciar sesión con ChatGPT desde el selector de modelos.\",\"action\":\"signin\"},\"chatgpt_plan_disabled\":{\"title\":\"Plan de ChatGPT sin habilitar\",\"hint\":\"Autorizá el uso de tu plan desde el selector de modelos o usá otro proveedor.\",\"action\":\"signin\"},\"chatgpt_unauthorized\":{\"title\":\"ChatGPT no aceptó la sesión\",\"hint\":\"Revisá la cuenta elegida y los permisos; si persiste, iniciá sesión de nuevo.\",\"action\":\"signin\"},\"chatgpt_forbidden\":{\"title\":\"ChatGPT rechazó el acceso\",\"hint\":\"Una política o región impidió la solicitud. Probá con otro proveedor.\"},\"chatgpt_not_eligible\":{\"title\":\"Tu cuenta no puede usar su plan acá\",\"hint\":\"ChatGPT no habilita el plan para este usuario o espacio de trabajo. Usá otro proveedor.\"},\"chatgpt_usage_limit\":{\"title\":\"Límite de uso de ChatGPT alcanzado\",\"hint\":\"Revisá tu uso en chatgpt.com/settings/usage o elegí otro proveedor.\",\"action\":\"usage\"},\"chatgpt_unsupported\":{\"title\":\"ChatGPT no admite esta solicitud\",\"hint\":\"El modelo o una función pedida no está disponible con tu plan. Elegí otro modelo.\"},\"chatgpt_route\":{\"title\":\"Ruta no permitida\",\"hint\":\"ChatGPT no admite esta operación con el plan de suscripción.\"},\"chatgpt_denied\":{\"title\":\"Permisos de ChatGPT insuficientes\",\"hint\":\"La sesión no autoriza esta operación. Cerrá sesión e iniciá de nuevo.\",\"action\":\"signin\"},\"chatgpt_incomplete\":{\"title\":\"Respuesta incompleta\",\"hint\":\"ChatGPT cortó la respuesta antes de terminar. Reintentá.\"},\"chatgpt_invalid_client\":{\"title\":\"Cliente de ChatGPT inválido\",\"hint\":\"El registro de Tasky ya no es válido. Cerrá sesión e iniciá de nuevo.\",\"action\":\"signin\"},\"interrupted\":{\"title\":\"Respuesta interrumpida\",\"hint\":\"La conexión se cortó antes de terminar. Reintentá.\"}}"
const statusJSON = "{\"unauthorized\":401,\"payment_required\":402,\"forbidden\":403,\"moderation\":403,\"model_not_found\":404,\"not_found\":404,\"data_policy\":404,\"rate_limited\":429,\"payload_too_large\":413,\"context_length\":413,\"unavailable\":503,\"bad_gateway\":503,\"server_error\":503,\"network\":504,\"timeout\":504,\"not_configured\":400,\"invalid_reasoning\":400,\"chatgpt_not_signed_in\":401,\"chatgpt_reauth_required\":401,\"chatgpt_plan_disabled\":403,\"chatgpt_unauthorized\":401,\"chatgpt_forbidden\":403,\"chatgpt_not_eligible\":403,\"chatgpt_usage_limit\":429,\"chatgpt_unsupported\":400,\"chatgpt_route\":403,\"chatgpt_denied\":403,\"chatgpt_invalid_client\":502,\"interrupted\":502}"

func errorContract(err error) (int, string, Object) {
	var le *llm.Error
	kind := "unknown"
	status := 0
	retriable := true
	if errors.As(err, &le) {
		kind = le.Kind
		status = le.Status
		retriable = le.Retriable
		if kind == "" {
			kind = "unknown"
		}
	}
	labels := map[string]Object{}
	_ = json.Unmarshal([]byte(errorLabelsJSON), &labels)
	label := labels[kind]
	if label == nil {
		label = labels["unknown"]
	}
	codes := []int{}
	if status > 0 {
		codes = append(codes, status)
	}
	human := Object{"title": label["title"], "hint": label["hint"], "codes": codes, "retriable": retriable}
	if label["action"] != nil {
		human["action"] = label["action"]
	}
	statuses := map[string]int{}
	_ = json.Unmarshal([]byte(statusJSON), &statuses)
	n := statuses[kind]
	if n == 0 {
		n = 502
	}
	return n, kind, human
}
