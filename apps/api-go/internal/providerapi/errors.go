package providerapi

type errorLabel struct{ title, hint, action string }

var errorLabels = map[string]errorLabel{
	"unauthorized":            {"API key inválida", "Revisá que la clave esté bien pegada en el selector de modelos.", ""},
	"payment_required":        {"Sin créditos", "Cargá créditos en tu proveedor o elegí un modelo gratuito.", ""},
	"forbidden":               {"Acceso denegado", "El proveedor rechazó la solicitud. Verificá los permisos de tu clave.", ""},
	"moderation":              {"Contenido bloqueado", "El proveedor marcó el mensaje por moderación. Reformulalo.", ""},
	"rate_limited":            {"Límite de peticiones", "Demasiadas solicitudes seguidas. Esperá unos segundos o cambiá de modelo.", ""},
	"payload_too_large":       {"Solicitud muy grande", "Quitá adjuntos grandes o abrí un chat nuevo.", ""},
	"context_length":          {"Conversación demasiado larga", "Abrí un chat nuevo o quitá adjuntos: el modelo no admite tanto contexto.", ""},
	"unavailable":             {"Servicio saturado", "El proveedor está al máximo. Probá otro modelo.", ""},
	"server_error":            {"Falla del proveedor", "El servidor de inferencia falló temporalmente. Reintentá.", ""},
	"bad_gateway":             {"Pasarela caída", "Error intermitente del proveedor. Reintentá.", ""},
	"timeout":                 {"Tiempo de espera agotado", "El modelo tardó demasiado. Reintentá o probá un modelo más rápido.", ""},
	"network":                 {"Sin conexión", "No se pudo contactar al proveedor. Verificá tu conexión.", ""},
	"model_not_found":         {"Modelo no disponible", "El proveedor no reconoce este modelo. Elegí otro en el selector.", ""},
	"data_policy":             {"Modelo bloqueado por privacidad", "Habilitá los modelos gratuitos en openrouter.ai/settings/privacy o elegí otro modelo.", ""},
	"tools_unsupported":       {"Modelo sin herramientas", "Este modelo no admite herramientas. Reintentá: Tasky usará el modo compatible.", ""},
	"bad_request":             {"Solicitud rechazada", "El modelo no aceptó la solicitud. Probá con otro modelo.", ""},
	"unprocessable":           {"Solicitud rechazada", "El modelo no aceptó la solicitud. Probá con otro modelo.", ""},
	"not_found":               {"Recurso no encontrado", "Verificá la URL del proveedor y el modelo elegido.", ""},
	"empty_response":          {"Respuesta vacía", "El modelo no devolvió texto. Reintentá o elegí otro modelo.", ""},
	"not_configured":          {"Falta configurar la IA", "Agregá una API key en el selector de modelos.", ""},
	"invalid_reasoning":       {"Razonamiento no disponible", "Elegí otro nivel o Automático desde el selector junto a Enviar.", ""},
	"aborted":                 {"Respuesta detenida", "", ""},
	"unknown":                 {"Error inesperado", "Algo salió mal. Reintentá o cambiá de modelo.", ""},
	"chatgpt_not_signed_in":   {"Sesión de ChatGPT requerida", "Iniciá sesión con ChatGPT desde el selector de modelos.", "signin"},
	"chatgpt_reauth_required": {"Sesión de ChatGPT vencida", "Volvé a iniciar sesión con ChatGPT desde el selector de modelos.", "signin"},
	"chatgpt_plan_disabled":   {"Plan de ChatGPT sin habilitar", "Autorizá el uso de tu plan desde el selector de modelos o usá otro proveedor.", "signin"},
	"chatgpt_unauthorized":    {"ChatGPT no aceptó la sesión", "Revisá la cuenta elegida y los permisos; si persiste, iniciá sesión de nuevo.", "signin"},
	"chatgpt_forbidden":       {"ChatGPT rechazó el acceso", "Una política o región impidió la solicitud. Probá con otro proveedor.", ""},
	"chatgpt_not_eligible":    {"Tu cuenta no puede usar su plan acá", "ChatGPT no habilita el plan para este usuario o espacio de trabajo. Usá otro proveedor.", ""},
	"chatgpt_usage_limit":     {"Límite de uso de ChatGPT alcanzado", "Revisá tu uso en chatgpt.com/settings/usage o elegí otro proveedor.", "usage"},
	"chatgpt_unsupported":     {"ChatGPT no admite esta solicitud", "El modelo o una función pedida no está disponible con tu plan. Elegí otro modelo.", ""},
	"chatgpt_route":           {"Ruta no permitida", "ChatGPT no admite esta operación con el plan de suscripción.", ""},
	"chatgpt_denied":          {"Permisos de ChatGPT insuficientes", "La sesión no autoriza esta operación. Cerrá sesión e iniciá de nuevo.", "signin"},
	"chatgpt_incomplete":      {"Respuesta incompleta", "ChatGPT cortó la respuesta antes de terminar. Reintentá.", ""},
	"chatgpt_invalid_client":  {"Cliente de ChatGPT inválido", "El registro de Tasky ya no es válido. Cerrá sesión e iniciá de nuevo.", "signin"},
	"interrupted":             {"Respuesta interrumpida", "La conexión se cortó antes de terminar. Reintentá.", ""},
}

func retriableKind(k string) bool {
	switch k {
	case "rate_limited", "unavailable", "bad_gateway", "server_error", "timeout", "network", "empty_response", "unknown", "interrupted":
		return true
	}
	return false
}
