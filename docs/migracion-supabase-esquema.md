# Tasky: borrador del esquema de fase 1

Estado: propuesta para aprobación; no aplicar como migración.

## Acordado

- Organización única en esta fase: entero 1, con FK directa a `organizaciones` desde todas las demás tablas propias de Tasky.
- Nombres en español, tablas en lowerCamelCase y columnas con un único guión bajo después del prefijo. En PostgreSQL se citan los nombres mixtos.
- Primera columna `ID_organizacion`; después del contenido: `BL_estado`, `DT_fechaCreacion`, `DS_programaCreacion`, `DT_fechaModificacion`, `DS_programaModificacion`.
- Al insertar, los dos pares de auditoría coinciden. Al actualizar, creación se conserva y modificación identifica el momento y el programa que escribió. La organización 1 ya existe y no se migran credenciales.
- No activar login propio ni cambiar de Node a Go en esta fase.

## Modelo propuesto

| Tabla | Padre o relación | Qué conserva |
| --- | --- | --- |
| proyectos | organización | Identificador local, nombre y fecha de negocio si existe |
| areas | proyecto de la misma organización | Identificador local, nombre, posición y atributos de área |
| chats | área del mismo proyecto y organización | Identificador local, título, orden y fijado |
| mensajes | chat de la misma área, proyecto y organización | Orden estable, rol, contenido, fecha original y atributos variables del rol |
| resumenChat | chat, máximo un resumen de compactación por chat | Texto y frontera temporal usada para compactar |
| archivos | proyecto obligatorio; área cuando la procedencia esté verificada | Ruta original, ruta privada del objeto, tamaño, tipo, hash y origen conocido |
| archivosMensaje | mensaje y archivo del mismo proyecto y organización | Tipo de vínculo comprobado: adjunto o resultado generado |

Los identificadores locales de área y chat no son globalmente únicos. Las claves deben preservar su ámbito y rechazar una relación cruzada por organización, proyecto o área donde corresponda. El resumen de área o proyecto, si se detecta como documento Markdown en el origen, no se confunde con el resumen de compactación. La ruta a un objeto de Storage no es una FK a tablas internas de Supabase.

## Decisiones por confirmar

1. Supabase como fuente activa de proyectos, áreas y chats, o mantener sincronización con el catálogo local. Recomendación: Supabase como fuente única; el catálogo local sirve de entrada y respaldo.
2. Borrado: qué se desactiva y cómo conservar archivos aún referenciados. Recomendación inicial: no configurar borrado en cascada de archivos ni borrar objetos de Storage como efecto de borrar un chat.
3. Auditoría inicial de datos heredados: conservar fechas originales como datos de negocio si están verificadas y usar las columnas de auditoría para el momento/programa de importación. No inventar fechas ni autores históricos.

## Verificación antes del cambio de fuente

- Probar inserción válida y rechazo de organización inexistente y de padres de otro ámbito; usar IDs de chat repetidos en áreas distintas como caso de control.
- Verificar catálogo de PostgreSQL: caso y orden de columnas, claves, restricciones y permisos. Verificar que creación y modificación coincidan al insertar, y que al editar solo cambie modificación.
- Preservar chats vacíos y rutas antiguas; reportar filas malformadas o vínculos sin evidencia. Repetir la importación sin duplicar, sin pisar ediciones y sin alterar auditoría ya registrada.
- Confirmar que el frontend conserva sus rutas y selecciones, y verificar bytes mediante hash. No retirar la persistencia anterior hasta validar la importación y tener ruta de reversión.
