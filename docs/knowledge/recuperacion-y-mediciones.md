# Recuperación y mediciones

Observaciones del 10 de diciembre de 2026.

## Un código 0 puede ser una salida inesperada

Los servicios de larga duración pueden finalizar con código 0. Una política limitada a salidas con error conserva ese resultado y deja de ejecutarlos.

Se añadió `always` como política explícita. El apagado solicitado sigue distinguiéndose de una salida natural y cancela los reintentos. La prueba usa un auxiliar que emite una línea, finaliza con código 0 y debe arrancar otra vez.

La cobertura está en `TestRemoteSupervisorRecoversZeroExitAndReattaches` de [session_test.go](../../internal/session/session_test.go).

## La intención de apagar debe sobrevivir al proceso

La recuperación del supervisor necesita conocer los servicios deseados. Si la orden de apagar se persistiera después de terminar los procesos, una caída intermedia podría dejar una lista anterior para el siguiente arranque.

El apagado escribe primero la lista vacía y una marca que reconoce el lanzador. Esa marca también evita que el sondeo interprete el cierre explícito como una caída que deba recuperar.

La prueba de sesión comprueba que `desired.json` contiene una lista vacía después del apagado. El orden de operaciones está en [host.go](../../internal/session/host.go).

## Recuperar la interfaz requiere conservar al dueño de los servicios

Con Job Objects, la caída del proceso que posee el job limpia sus descendientes. Ese comportamiento hacía que una caída de la TUI terminara los servicios cuando ambos compartían proceso.

El supervisor pasó a un proceso independiente. En la comprobación manual de Windows se terminó primero la interfaz y se confirmó que el PID del servicio seguía siendo el mismo. Después se terminó el servicio y cambió su PID por recuperación. Por último, se terminó el supervisor y el lanzador restauró los servicios en otro supervisor.

Esta comprobación usó auxiliares y directorios temporales. La prueba automatizada de sesión cubre reconexión, persistencia y recuperación mediante el mismo límite RPC.

## La ausencia de un evento Windows deja abierta la causa de un cierre

Al investigar un cierre de DevLauncher, no aparecía un evento asociado a su ejecutable. Los errores solo se emitían en la terminal y los logs se conservaban en memoria, de modo que ese episodio quedó sin causa confirmada.

Se incorporaron registros persistentes de actividad, errores del lanzador y captura de fallos del runtime. La existencia de un archivo de fallos con su cabecera solo acredita el arranque del componente. Un pánico recuperado por Bubble Tea se registra por stderr, mientras un pánico no recuperado también puede dejar el stack en el archivo del runtime.

La prueba `TestCrashOutputContainsStack` provoca un pánico real en otro proceso y verifica el contenido guardado. Una terminación forzada externa puede dejar únicamente el evento de salida observado por el lanzador. Identificar quién ordenó terminarlo requiere evidencia del sistema operativo.

## La memoria retenida y las asignaciones acumuladas responden preguntas distintas

La carga fría de un documento de unos 250 KB produjo aproximadamente 94 MB de asignaciones acumuladas en el benchmark, mientras una medición separada informó entre 4 y 5 MiB de heap vivo tras GC al abrir documentos grandes.

La caché pequeña redujo el coste de las reaperturas. Cerrar el documento también dejó memoria disponible para reutilización por el runtime, sin una reducción inmediata equivalente del working set.

Al comparar cambios, conservar las condiciones de compilación y declarar qué proceso y qué medida se está observando. La separación posterior en tres procesos requiere volver a medir la memoria total de la sesión. Las cifras y sus condiciones están en [rendimiento.md](../rendimiento.md).
