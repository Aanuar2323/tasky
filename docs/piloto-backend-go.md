# Piloto del backend Go (en desarrollo)

Se conserva el backend Node como referencia y como arranque predeterminado hasta cerrar la equivalencia. La nueva API es nativa en Go; no hace proxy a Node. El motor de generación y edición documental Python sigue siendo el mismo y el frontend Next.js no cambia. Las rutas legacy todavía representan un usuario local y la organización histórica 1 según las RPC existentes. No activar el piloto V2 de identidad desde este servidor.

## Arranque local experimental

Usar exclusivamente una base Supabase **desechable**, con las migraciones legacy existentes, sin datos históricos de usuarios. No ejecutar Node y Go simultáneamente con las mismas credenciales ni workspace. Las credenciales de prueba de proveedor son opcionales. Ejecutar desde `apps/api-go` con Go 1.26 o superior y el entorno Python del Doc Engine instalado según `apps/api/docengine/requirements.txt`.

```sh
cd apps/api-go
export TASKY_GO_EXPERIMENTAL=1
export TASKY_CHAT_STORAGE=supabase
# Configurar TASKY_SUPABASE_URL y TASKY_SUPABASE_SECRET_KEY
# de un proyecto de prueba, no de producción.
export STORAGE_ROOT=/ruta/privada/a/credenciales-de-prueba
export CORS_ORIGIN=http://localhost:3000
go run ./cmd/tasky-api
```

El proceso rechaza modos sin Supabase y bind que no sea loopback; solo permite Origin/Host locales. Genera un directorio de caché desechable privado e hidrata archivos desde Supabase. No importa automáticamente el contenido de `STORAGE_ROOT` como datos de aplicación. En una ejecución aislada, se puede dirigir `TASKY_WORKSPACE_CACHE` a un directorio padre existente; la API crea y limpia únicamente un subdirectorio propio.

## Docker (preparado, aún no validado ejecutando una imagen)

En Linux, copiar `apps/api/.env.go-pilot.example` a `apps/api/.env.go-pilot` y configurar un proyecto de prueba. No usar el fichero real `.env`. El compose piloto tiene su propio volumen de credenciales y escucha solamente en loopback, utilizando red host para este ensayo.

```sh
docker compose -f compose.go-pilot.yml up --build
```

El compose habitual sigue seleccionando Node. No está autorizado publicar el piloto en Internet ni cambiar el servicio real.

## Pruebas

```sh
cd apps/api-go
go test -race ./...
go vet ./...
go build ./cmd/...
```

Los ensayos usan archivos temporales, TLS Supabase simulado, proveedor IA simulado y documentos sintéticos. Algunas comparaciones ejecutan localmente el Node de referencia con almacenamiento temporal permitido bajo el runner de pruebas; instalar dependencias npm antes de ejecutarlas. No conectar pruebas automáticas a datos reales.

## Alcance y puertas pendientes

- No confundir que una ruta está registrada con equivalencia completa. La comparación de contratos se amplía antes de cambiar el arranque por defecto.
- No se ha validado la conectividad real de las credenciales OAuth ni de proveedores. Los tests equivalentes usan tokens/catálogos/respuestas inventados.
- Importación histórica: inventario y dry-run; aplicación intencionadamente bloqueada hasta confirmar destino, ownership y respaldo, separada de esta fase.
- Identidad V2: adaptadores Go probados aisladamente, no montados automáticamente. El piloto V2 original conserva su stack y frontera actuales.
- Se requiere un ensayo de integración con Supabase descartable real y Docker antes de considerar apta la sustitución de Node.

### ChatGPT experimental

La autenticación de ChatGPT como proveedor IA no es la identidad de usuario Tasky. Está apagada por defecto incluso en el piloto Go. Con `TASKY_GO_CHATGPT_EXPERIMENTAL=1` se habilitan los handlers locales y el cliente Responses, usando un directorio separado de credenciales (`TASKY_GO_CHATGPT_CREDENTIALS_DIR`, por defecto `STORAGE_ROOT/credentials/chatgpt-go-pilot`). No copiar credenciales Node ni reutilizar una sesión de producción. El gestor de credenciales Go utiliza protecciones de filesystem Linux, por lo que otras plataformas permanecen bloqueadas. Docker bloquea login por defecto; únicamente en red host local se permite el opt-in adicional `TASKY_CHATGPT_ALLOW_CONTAINER=1`. Los flujos OAuth/Responses se ensayan con emisores y tokens sintéticos, no con una cuenta real.

### Medición preliminar en entorno aislado

Dos ejecuciones del proceso API con el mismo endpoint HTTP /health (300 peticiones por ensayo): Go, arranque 27–52 ms, RAM residente 16 MiB, mediana de respuesta 0,17 ms; Node referencia, arranque 320–352 ms, RAM residente 73–74 MiB, mediana 0,40–0,48 ms. Go hidrató un manifiesto vacío desde TLS simulado; Node utilizó el modo local exclusivo del runner. No se comparó una petición de chat con IA ni grandes archivos. Son observaciones locales, no una promesa de rendimiento productivo.

## Resultado de QA del 30 de diciembre

- 209 pruebas/subpruebas Go aprobadas con `-race` en 13 paquetes; `go vet` y compilación estática de API/importador aprobadas.
- 507 pruebas backend Node, 33 web, 110 Python aprobadas; compilación Next.js exitosa.
- Inventario automático: 36 métodos/rutas legacy presentes; 38 comparaciones HTTP exactas de proyecto con Node; fixtures de proveedores y documentos comparadas.
- PostgreSQL 17.12 y PostgREST 13.0.7 reales, ejecutados sin Docker en un clúster local efímero. Se aplicaron las 18 migraciones existentes y se ejecutaron las pruebas SQL legacy `integridadCatalogo`, `operacionesHistorial`, `operacionesArchivos`. No se cambió ninguna migración.
- Chromium real + Next.js + API Go + PostgreSQL/PostgREST: crear espacio, enviar chat por SSE, recargar historial, generar Word por herramienta IA simulada, comprobar y descargar bytes Word, desactivar chat y comprobar que historial y archivo devuelven 404 mientras otros chats permanecen activos y las filas históricas no se borran físicamente. Dos llamadas IA simuladas para dos turnos; se verificaron cuatro mensajes de organización 1. Storage usa objetos de prueba en memoria; no es Supabase Storage real.
- El runner descarta su clúster y sus objetos al salir. No se usó ninguna credencial real.

Reproducir tras construir Next y la API: `python3 apps/api-go/qa/browser-smoke.py --postgres`. Requiere variables `TASKY_QA_GO_BINARY`, `TASKY_QA_CHROME`, `TASKY_QA_PLAYWRIGHT_MODULE`, `TASKY_QA_POSTGRES_BIN`, `TASKY_QA_POSTGRES_SHARE`, `TASKY_QA_POSTGREST_BIN` apuntando a binarios/dependencias instalados localmente (no a servicios). Sin `--postgres` el backend de datos también es simulado. La prueba elige puertos locales y aborta si 3000/8787 están en uso. Nunca recibe un DSN externo.

Observación ajena a esta migración: al intentar ejecutar dos pruebas SQL V2 antiguas después de todas las migraciones, `identidadMembresias.sql` esperaba acceso directo al esquema privado identidad (revocado por la frontera posterior) y `catalogoCompartido.sql` esperaba una clase de error distinta de la denegación vigente. Se conservaron sin modificaciones; revisar cuando se retome el login V2. No son fallos introducidos por Go, ni constituyen una certificación del piloto V2.

Aún no se ha ejecutado la imagen Docker, Storage real ni ChatGPT/otros proveedores reales. No se ha cambiado el backend por defecto. Las diferencias residuales en casos extremos de documentos, metadata de errores y recuperación de JSON corrupto siguen delimitadas; no se promete equivalencia universal para archivos/modelos arbitrarios.

Para probar la imagen ya construida con el mismo navegador y datos sintéticos en Linux:

```sh
docker build -f docker/Dockerfile --target go-pilot -t tasky:go-pilot .
# Definir TASKY_QA_CHROME y TASKY_QA_PLAYWRIGHT_MODULE según instalación local.
TASKY_QA_GO_IMAGE=tasky:go-pilot python3 apps/api-go/qa/browser-smoke.py
```

El runner levanta un contenedor único con la red host, no monta almacenamiento de usuario, usa una CA de prueba y un gateway local simulado, y elimina solamente su contenedor al terminar. Si se dispone de PostgreSQL/PostgREST binarios, se puede combinar `--postgres` con esta modalidad. Esta modalidad Docker está preparada pero no ejecutada en el entorno de desarrollo actual.
