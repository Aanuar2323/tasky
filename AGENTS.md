# Trabajo con bases de datos de Tasky

El orquestador define y aprueba la estructura de la base de datos. Antes de modificar tablas, campos, llaves, políticas o migraciones adicionales, presentar la propuesta y esperar aprobación.

Ejecutar pruebas con datos sintéticos solo en bases locales desechables o dentro de transacciones con rollback. Verificar el descarte o el rollback, incluidas las filas y los objetos de prueba. Distinguir los catálogos de configuración requeridos por la aplicación de los fixtures.

Si un rollback falla y es imprescindible limpiar, verificar antes y después las claves primarias exactas de las filas sintéticas creadas por esa corrida. Limitar cualquier DELETE a esas filas. Conservar los datos del usuario y usar baja lógica en el código funcional.
