# Ensayo de actualización de fase 1

Ejecutar desde la raíz del repositorio con Docker y la imagen local `postgres:16-alpine`:

```bash
bash supabase/pruebas/fase1Actualizacion.local.sh
```

El script requiere que el nombre de contenedor `tasky-fase1-upgrade-qa` esté libre. Crea PostgreSQL con red deshabilitada, roles y un esquema Auth sintético. Instala las migraciones `202612052*.sql` en orden de nombre. La migración de Storage necesita una tabla mínima sintética `storage.buckets`; el ensayo no instala Storage ni conserva objetos. Tras insertar fixtures, crea una base copiando fase 1 y aplica a la copia `20261206*.sql` en orden. Compara todas las columnas de todas las filas de las nueve tablas originales, sus conteos y estados, y las definiciones de PK y FK. El inventario se imprime en pantalla y los archivos de comparación son temporales.

Los fixtures contienen proyectos, áreas y chats activos y dados de baja, hijos activos bajo padres dados de baja, mensajes y resúmenes, historial anterior, un adjunto y metadatos de archivos para reglas y contexto. En fase 1 no existen tablas relacionales de reglas o contexto: sus rutas se representan en `archivos`, sin contenido de bytes. Las tablas `reglasArea` y `contextoArea` aparecen en la migración de identidad y no reciben backfill en este ensayo.

El usuario sintético sin membresía no puede consultar el catálogo de la organización 1 y la organización creada recibe un ID distinto y un catálogo vacío. Un administrador sintético asignado explícitamente a la organización 1 no ve chats ni metadatos de adjuntos sin fila lateral. Esta asignación y los usuarios de la comprobación se revierten con `ROLLBACK`. La inserción sintética en `auth.users` modela la identidad para las RPC, no prueba el registro con GoTrue.

## Preflight y criterios de corte

Antes de una actualización real, el responsable debe identificar la versión exacta y orden de migraciones aplicadas, revisar dependencias y extensiones, capacidad, permisos, accesos legacy y estado de la secuencia de organizaciones. Es necesario obtener un respaldo recuperable y validarlo mediante restauración aislada. El ensayo no inspecciona ningún entorno real.

Detener el corte ante fallos de migración, diferencias no explicadas en el inventario histórico o sus FK, acceso V2 inesperado a históricos sin asignación, errores de autorización, pérdida de una baja lógica, o falta de restauración verificada. Los conteos y hashes o comparaciones de los datos reales deben producirse y evaluarse dentro de un entorno autorizado por el responsable, sin trasladarlos a este ensayo.

La estrategia reversible requiere conservar el respaldo anterior y una ventana de mantenimiento. Si ya se aceptaron escrituras tras el corte, la restauración de ese respaldo perdería esas escrituras salvo que exista un procedimiento de reconciliación validado. El ensayo no prueba la reversión de migraciones sobre una base con escrituras posteriores.

La prueba cubre solo metadatos. Quedan pendientes el inventario y la integridad de los bytes del bucket legacy, la consistencia entre objetos y metadatos, Storage y su configuración de acceso, además de un plan aprobado de atribución y acceso al historial. Ningún propietario de datos históricos se deduce de los fixtures.

El script elimina únicamente su contenedor, su volumen y su directorio temporal. La imagen de PostgreSQL debe existir previamente y no se elimina.
