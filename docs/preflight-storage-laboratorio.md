# Ensayo de Storage para el piloto

Solo para desarrollo. Usa datos, credenciales y recursos desechables. No lo apuntes a un proyecto Supabase enlazado ni a una base compartida.

## Ejecutar con Docker Compose

En un checkout limpio del piloto con este parche aplicado, instala las dependencias de Node y confirma que el daemon local tiene al menos 8 GiB libres, 100.000 inodos y soporte de atributos extendidos. Las imágenes deben estar presentes: `postgres:16-alpine`, `supabase/gotrue:v2.177.0`, `postgrest/postgrest:v13.0.7` y `supabase/storage-api:v1.25.7`. El preflight no descarga imágenes.

```sh
node --test supabase/pruebas/storage-local-qa/*.test.cjs apps/api/tests/descarga-laboratorio.test.js
env -i PATH="$PATH" HOME="$HOME" node supabase/pruebas/storage-local-qa/preflight.cjs --ejecutar
```

El runner usa el socket Docker local, un proyecto con nombre aleatorio, puertos loopback y un certificado temporal para el gateway. Storage crea los roles del stack antes de iniciar Auth y PostgREST; el runner retira el acceso administrativo del rol de PostgREST. Luego aplica las migraciones existentes a la base desechable. Al terminar elimina solo el proyecto, su volumen y su directorio propios. No usa `docker prune`.

## Evidencia del 6 de diciembre de 2026

El ensayo integral se ejecutó **sin Docker**, con procesos oficiales extraídos de las imágenes en la computadora de trabajo: PostgreSQL 16.16 (Debian), GoTrue v2.177.0, PostgREST v13.0.7 y Storage v1.25.7. Se reutilizaron el gateway HTTPS, los fixtures SQL y el ensayo de esta carpeta. Los cuatro servicios se limitaron a loopback. La corrida final salió con código 0 y se descartaron los archivos y la base desechable.

- Autenticación real y descarga exacta de cuatro bytes por el dueño, con respuesta `private, no-store`.
- Otro miembro, el administrador sin propiedad y otro usuario de otra organización no descargaron por Tasky. La baja lógica y la revocación del permiso bloquearon la lectura; el alta lógica restauró el acceso antes de revocarlo.
- Con JWT legacy de servicio, los dos GET directos de Storage devolvieron los bytes, y se emitió un enlace firmado como control positivo. Los cuatro JWT de usuario fueron denegados en ambos GET y al pedir firma. En estas rutas Storage v1.25.7 devolvió HTTP 400 con una denegación en el JSON; no se acepta cualquier 400.
- Los 19 tests del arnés y la descarga pasaron. La variante en Docker Compose y la clave `sb_secret_` real no se ejecutaron. La clave publicable del gateway es sintética.

No se aplicaron migraciones a producción, publicaron cambios, atribuyeron archivos históricos ni activó IA real.
