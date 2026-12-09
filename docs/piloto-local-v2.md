# Piloto V2 local desechable

Entrada nueva exclusivamente local y apagada por defecto. Desde la raíz, con Node, dependencias del proyecto, `/usr/bin/chromium`, Docker y las imágenes `postgres:16-alpine`, `supabase/gotrue:v2.177.0`, `postgrest/postgrest:v13.0.7` y `axllent/mailpit:v1.27` ya instaladas:

```sh
# Corre build, pruebas y limpieza; no descarga imágenes.
TASKY_PILOTO_LOCAL=1 apps/web/piloto-local/ejecutar.sh
# Arranca una base nueva sin ejecutar QA y mantiene el piloto abierto; Ctrl-C para limpiar.
TASKY_PILOTO_LOCAL=1 apps/web/piloto-local/ejecutar.sh --servir
```

La entrada web es `http://127.0.0.1:3350/laboratorio/cuenta`. El buzón sintético está en `http://127.0.0.1:3352` y recibe correo solo en el contenedor Mailpit; no hay entrega externa configurada. El proceso aborta si ya existe `.next-integracion`, un nombre de recurso o puerto necesario; no elimina ese recurso. El script crea sus contenedores, red y base, verifica limpieza de volúmenes y puertos y no modifica bases existentes. Usa credenciales y firma de ensayo únicamente. Para prueba interactiva, crear cuentas con direcciones sintéticas y confirmar desde el buzón local; los datos se pierden al salir.

La frontera web permite exclusivamente cuenta, confirmación, invitación, acciones específicas y assets estáticos necesarios para esas páginas según el manifiesto de la build; el asset de la página legacy se comprueba denegado. La frontera de datos permite únicamente las operaciones necesarias de Auth y una lista fija de RPC V2: no reenvía tablas REST, Storage, funciones legacy, solicitud IA ni admin. Rechaza caminos codificados, puntos, barras dobles y claves administrativas; las autorizaciones siguen dependiendo de JWT verificado y de las RPC, no de la allowlist. Los nombres y puertos de destino son constantes en el código de la frontera; no son configurables por una petición. La UI indica que IA y archivos no están habilitados.

El stack es solo para un equipo de confianza, no es un despliegue ni una barrera entre usuarios del mismo host: Next interno, GoTrue, PostgREST y Mailpit también escuchan en puertos distintos de loopback; un proceso local puede acceder a ellos directamente. La base no se publica al host; los contenedores se comunican por una red Docker propia, cuya pertenencia debe permanecer controlada. La prueba inspecciona los bindings publicados y los sockets. No se garantiza seguridad frente a un usuario con acceso al host o al daemon Docker. No se cambian grants legacy ni se comparte una base con el modo anterior. Una posible migración o despliegue necesita otra aprobación y un diseño propio; no usar este script como servicio de producción.

La build de Next aún contiene la página legacy, pero solo es accesible directamente por el puerto interno de loopback; la entrada piloto del puerto 3350 la rechaza. Las migraciones V2 y los datos del ensayo son desechables; no hay permisos de producción, proveedor de IA, Storage, carga ni descarga de archivos. El acceso interno de pruebas a la API de administración de Auth y a PostgreSQL sirve solo para crear fixtures y simular revocación; el gateway piloto los rechaza. La publicación de IA sigue deshabilitada y el conflicto de locks sigue sin resolver.

## Resultado del ensayo del 6 de diciembre de 2026

`TASKY_PILOTO_LOCAL=1 apps/web/piloto-local/ejecutar.sh` pasó con PostgreSQL, GoTrue, PostgREST, Mailpit y Chromium locales: registro/confirmación y recuperación reales, login, dos pestañas y renovación concurrente, dos organizaciones, invitación/canje, edición de contenido compartido, chat privado, baja y revocación, y `private, no-store` en páginas y callbacks comprobados. La prueba de frontera comprobó opt-in, `/`, rutas legacy/IA/Storage/admin, caminos alterados y bindings loopback. La última ejecución midió 1.093 ms para registro/confirmación, 194 ms de navegación caliente y 368 ms para dos renovaciones concurrentes; son observaciones locales, no objetivos de producción. Tras terminar no quedaron contenedores, red ni puertos de esta ejecución.  No se probó conectividad desde otra máquina ni se considera esta instalación una separación frente a procesos locales.

`--servir` solo aplica migraciones a su propia base. La organización histórica y la configuración maestra de las migraciones pueden existir. Las cuentas, organizaciones de prueba, membresías, proyectos, chats e invitaciones de QA pertenecen exclusivamente a la ejecución automática. SIGINT y SIGTERM cierran la sesión y descartan su base y buzón.
