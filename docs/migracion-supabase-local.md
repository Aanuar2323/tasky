# Migrar Tasky local a Supabase

La fase 1 usa Postgres para proyectos, áreas, chats, mensajes y resúmenes, y un espacio privado de Supabase Storage para archivos. La organización inicial es el entero 1. No incluye login, Go ni despliegue público. Docker publica los puertos en localhost; dentro del contenedor la API escucha en la interfaz necesaria para el mapeo local.

## 1. Detener y respaldar

Desde la raíz del repo, identifica la ruta efectiva del volumen de tu instalación. Con Compose sin personalizar es `./storage`. Si hay un proceso local fuera de Docker, detenlo también.

```sh
docker compose stop
umask 077
copia="../tasky-storage-respaldo-$(date +%Y%m%d-%H%M%S)"
cp -a ./storage "$copia"
node apps/api/scripts/importar-supabase.mjs "$copia"
```

La simulación no usa la red ni modifica la fuente. No sigas con un reporte bloqueado. El respaldo completo puede contener credenciales locales: guárdalo protegido y no lo adjuntes a GitHub ni lo compartas. Puedes compartir el reporte de la simulación; no incluye mensajes ni rutas personales.

## 2. Configurar y cargar

Usa el proyecto Tasky de Supabase donde se aplicaron las migraciones. Coloca `TASKY_SUPABASE_URL` y `TASKY_SUPABASE_SECRET_KEY` solo en `apps/api/.env`. No habilites `TASKY_CHAT_STORAGE=supabase` todavía. Nunca subas ni pegues la clave fuera de ese archivo local.

```sh
node --env-file=apps/api/.env apps/api/scripts/importar-supabase.mjs "$copia" --apply --respaldo-confirmado
```

Se guardan primero los catálogos, luego se verifica cada objeto por SHA-256 y después se importan mensajes y resúmenes. Los conflictos no sobrescriben registros remotos. El proceso se puede repetir con el mismo respaldo si se interrumpe. Si se bloquea, conserva ambas copias y corrige la incidencia antes de seguir.

## 3. Validar y activar

- Repite la importación sobre el mismo respaldo. Debe indicar cero nuevas escrituras e incidencias.
- Contrasta los conteos con la simulación. Comprueba un chat antiguo, un resumen, un adjunto y un documento generado.
- Configura `TASKY_CHAT_STORAGE=supabase` en `apps/api/.env` y vuelve a iniciar con `docker compose up -d --build`.
- Abre Tasky en localhost. Prueba crear un chat, enviar un mensaje, subir y descargar un archivo, y repetir tras reiniciar. Mantén un único proceso escritor de Tasky en la fase 1; el caché temporal no es un respaldo.
- No expongas los puertos al público: la conexión de proveedor ChatGPT no autentica usuarios de Tasky.

## 4. Revertir

La versión migrada no ofrece modo local de ejecución. Para volver atrás, detén la app, inicia la versión anterior de Tasky y usa una copia del almacenamiento que preservaste. Si ya hubo nuevas escrituras en Supabase, conserva esa copia y exporta los cambios antes de reconciliar o sobrescribir. No elimines registros ni objetos de Supabase como parte de la reversión.
