package storage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const DefaultGlobalRules = `# Reglas globales

**Instrucciones:** estas reglas aplican en todas las áreas que no tengan reglas propias. Agregalas desde el panel de reglas o escribilas acá, una por línea.

Ejemplos:
- "Respondé siempre en español neutro."
- "Usá montos en pesos argentinos con separador de miles."
- "Incluí un resumen ejecutivo al inicio de cada informe."
`
const DefaultLayer1 = `# Capa 1 — Instrucciones del proyecto

**Instrucciones:** escribí acá indicaciones permanentes para la IA en este proyecto: rol, tono, público y formato preferido. Mientras este archivo tenga solo esta plantilla, no se envía a la IA.
`
const DefaultLayer2Summary = `# Capa 2 — Resumen general del proyecto

**Instrucciones:** Describe aquí el propósito global del proyecto.
Este resumen se incluye SIEMPRE, en TODAS las áreas.
Mantenlo corto (2-4 líneas) para ahorrar tokens.

Ejemplos:
- "Este proyecto gestiona la documentación de una clínica."
- "Estamos desarrollando el plan de marketing para Q3."
- "Proyecto de automatización de informes financieros."

`
const DefaultLayer3 = `# Capa 3 — Criterios de calidad

**Instrucciones:** listá acá los controles que toda respuesta debe cumplir (por ejemplo, "citar la fuente de cada cifra"). Mientras este archivo tenga solo esta plantilla, no se envía a la IA.
`
const AreaRulesFile = "rules(ajkwygebfickuvaulwakfjbscfa).md"
const AreaSummaryFile = "summary(ajkwygebfickuvaulwakfjbscfa).md"

func AreaSummaryTemplate(name string) string {
	return `# Capa 2 — Resumen del área: ` + name + `

**Instrucciones:** Describe aquí:
- Propósito/objetivo de esta área específica
- Archivos clave que se generan aquí
- Convenciones de nomenclatura
- Formato o estilo preferido para los archivos

Este resumen se incluye SOLO cuando se trabaja en esta área.

`
}
func AreaRulesTemplate(name string) string {
	return `# Reglas del área: ` + name + `

**Instrucciones:** Configura reglas específicas para cómo responde la IA en esta área.

Ejemplos:
- "Todos los informes deben incluir un resumen ejecutivo."
- "Usar tono formal y datos cuantitativos."
- "Los archivos Excel deben tener formato de tabla con bordes."
- "Siempre incluir fecha y versión en los documentos."

Estas reglas aplican SOLO cuando se trabaja en esta área.

`
}

func InitialProjectCatalog() Catalog {
	var c Catalog
	_ = json.Unmarshal([]byte(`{"areas":[{"id":"a1","name":"Area #1","chats":[{"id":"c1","name":"Chat 1"}],"activeChatId":"c1"},{"id":"a2","name":"Area 2","chats":[{"id":"c1","name":"Chat 1"}],"activeChatId":"c1"},{"id":"a3","name":"Area 3","chats":[{"id":"c1","name":"Chat 1"}],"activeChatId":"c1"}],"activeAreaId":"a1"}`), &c)
	return c
}

// EnsureProjectScaffold initializes only the disposable cache. The caller must
// supply the authoritative catalog; no local copy of project metadata is created.
func EnsureProjectScaffold(root string, catalog Catalog) error {
	if catalog.Areas == nil {
		return errors.New("Catálogo de áreas requerido")
	}
	if err := rejectSymlinks(root); err != nil {
		return err
	}
	for _, dir := range []string{"info", "chat/areas", "tasks/inbox", "tasks/history", "files/generated", "ai/layer1", "ai/layer2/areas", "ai/layer3"} {
		p, e := cachePath(root, dir, false)
		if e != nil {
			return e
		}
		if e = os.MkdirAll(p, 0700); e != nil {
			return e
		}
	}
	defaults := map[string]string{"rules.md": DefaultGlobalRules, "ai/layer1/00-role-and-flow.md": DefaultLayer1, "ai/layer2/summary.md": DefaultLayer2Summary, "ai/layer3/qa.md": DefaultLayer3}
	for _, raw := range catalog.Areas {
		var a struct{ ID, Name string }
		if json.Unmarshal(raw, &a) != nil || !ValidID(a.ID) {
			continue
		}
		if a.Name == "" {
			a.Name = a.ID
		}
		dir := "ai/layer2/areas/" + a.ID
		defaults[dir+"/"+AreaSummaryFile] = AreaSummaryTemplate(a.Name)
		defaults[dir+"/"+AreaRulesFile] = AreaRulesTemplate(a.Name)
		p, e := cachePath(root, "history/areas/"+a.ID+"/files", false)
		if e != nil {
			return e
		}
		if e = os.MkdirAll(p, 0700); e != nil {
			return e
		}
	}
	for rel, content := range defaults {
		p, e := cachePath(root, rel, false)
		if e != nil {
			return e
		}
		if e = os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		f, e := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if os.IsExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		_, e = f.WriteString(content)
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
