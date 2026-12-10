# Concurrencia y terminal

Aprendizajes de implementación y auditoría del 10 de diciembre de 2026.

## Una consulta nueva invalida resultados y navegación anterior

Una búsqueda textual nueva se ejecuta de forma asíncrona. Pulsar `n` mientras estaba pendiente podía cancelar esa búsqueda e instalar coincidencias de la consulta anterior.

El modelo ahora distingue una consulta pendiente. La navegación entre coincidencias espera a que termine y las respuestas se aceptan por identificador de documento y solicitud. Mantener un token para la respuesta resulta insuficiente si el siguiente comando utiliza datos de una consulta que todavía está cambiando.

El comportamiento está cubierto por `TestPendingQueryIgnoresNextAndReloadDropsObsoleteRoot` en [integration_test.go](../../internal/tui/integration_test.go).

## El formato asíncrono también necesita una intención de navegación

La apertura de archivos grandes calcula el layout fuera del ciclo de actualización. Pulsar `G` antes de recibir el formato podía marcar la última línea mientras el viewport todavía mostraba el principio.

Se conserva un salto pendiente y se aplica al instalar el layout válido. Las modificaciones de formato deben preservar tanto el documento como la intención de lectura. La regresión está cubierta por `TestLastLineWhileFormattingLargeFile` en [integration_test.go](../../internal/tui/integration_test.go).

## La raíz autorizada puede cambiar antes de completar una referencia

Una recarga de configuración puede cambiar el directorio del proyecto mientras sigue pendiente la resolución de una referencia desde logs. El destino calculado con el contexto anterior ya puede estar obsoleto.

La apertura vuelve a contrastar el candidato con las raíces del proyecto y servicio de la configuración vigente. Las cargas del árbol y del documento también descartan respuestas de contextos anteriores. Al revisar recargas, comprobar el estado de las operaciones iniciadas antes del cambio.

La validación del candidato se realiza en [source_refs.go](../../internal/tui/source_refs.go).

## Las referencias file:// deben conservar el contexto del log

Para abrir stack traces de Node se incorporó soporte de referencias locales `file://`. Una exclusión general de URLs las descartaba. Permitirlas sin considerar el contexto hacía reconocer una referencia contenida dentro de una URL HTTP.

El detector distingue la referencia local independiente de la que forma parte de otra URL. También se incorporaron rutas con espacios y el nombre real del archivo al revelar candidatos con diferencias de mayúsculas en Windows.

Los casos de Node, Windows, espacios y URLs están en [references_test.go](../../internal/diagnostics/references_test.go).

## Un proceso de interfaz terminado desde fuera deja modos de terminal activos

La TUI puede restaurar la terminal al gestionar un error, pero una terminación forzada impide ejecutar su limpieza. Reiniciar directamente otra TUI puede hacer que esta tome como estado inicial una terminal ya modificada.

El lanzador captura el estado anterior al primer proceso de interfaz, libera los modos de mouse, pantalla y teclado que pudieron quedar activos y restaura los descriptores antes de reconectar. Esta responsabilidad permanece en el proceso que sobrevive a la interfaz.

La recuperación manual con ConPTY terminó la interfaz desde fuera y verificó que se podía abrir otra conservando el servicio. La restauración está en [terminal.go](../../internal/session/terminal.go).
