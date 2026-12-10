# Arquitectura actual

## Ejecución interactiva

El mismo binario se ejecuta en tres procesos de DevLauncher.

```text
Terminal
  Lanzador
    Interfaz TUI
        |
        | RPC autenticado sobre TCP loopback
        v
    Supervisor independiente
        |
        +-- Servicio y descendientes
        +-- Servicio y descendientes
```

El lanzador mantiene la terminal y vigila la interfaz. Comprueba el supervisor aproximadamente cada segundo. Recupera la interfaz con esperas de uno a cinco segundos. Si una ejecución de interfaz duró más de un minuto, reinicia el contador de fallos. Tras agotar cinco reintentos consecutivos, termina el lanzador y conserva el supervisor activo.

El supervisor arranca en una consola oculta e independiente en Windows y en una sesión propia en Unix. Posee los procesos administrados, los healthchecks, los buffers y los registros persistentes. La TUI consume snapshots y envía operaciones. Explorar archivos y renderizar código ocurre en el proceso de interfaz.

La sesión se identifica por la ruta absoluta del YAML, resolviendo enlaces cuando es posible y normalizando mayúsculas en Windows. Dos rutas equivalentes conectan con la misma sesión. El directorio bajo la caché del usuario contiene el endpoint, una credencial aleatoria y los registros. Los bloqueos del sistema operativo impiden abrir dos supervisores o dos lanzadores para la misma sesión.

El RPC acepta conexiones en `127.0.0.1` con un puerto asignado por el sistema y autentica la conexión antes de decodificar las solicitudes. El canal utiliza la biblioteca estándar de Go. Los comandos internos `internal-host` e `internal-ui` los invoca el lanzador.

## Estado y recuperación

Cada ejecución tiene un identificador. Los callbacks de una ejecución anterior se descartan cuando el servicio ya tiene otra ejecución.

Las dependencias se validan antes de arrancar. Los servicios independientes pueden iniciar concurrentemente. Los dependientes esperan a que sus requisitos estén disponibles. La detención recorre el orden inverso.

El supervisor registra los servicios activos o pendientes de reintento en `desired.json` después de las operaciones de control. Un supervisor nuevo vuelve a cargarlos desde el YAML actual. La recuperación de servicios fallidos usa la política de reinicio del servicio y una espera progresiva de hasta 32 segundos.

El apagado explícito escribe la lista deseada vacía y una marca `stopped` antes de cerrar los servicios. El lanzador reconoce esa marca para completar el apagado. Una apertura posterior de la app inicia una nueva sesión o reconecta con el supervisor disponible.

En Unix, los grupos de procesos permiten terminar descendientes durante un cierre controlado. Una terminación forzada del supervisor puede dejar procesos vivos. La recuperación informa los conflictos de puertos que encuentre. En Windows, los Job Objects con kill-on-close contienen los descendientes y los limpian cuando muere el supervisor.

## Paquetes

| Paquete | Responsabilidad |
| --- | --- |
| `cmd/devlauncher` | Argumentos, selección del modo y captura de fallos del runtime |
| `internal/config` | YAML estricto, valores predeterminados, rutas, overrides y validación |
| `internal/session` | Lanzador, RPC, bloqueos, conexión, recuperación y restauración de terminal |
| `internal/supervisor` | Estados, dependencias, operaciones y políticas de reinicio |
| `internal/process` | Procesos por plataforma, métricas e identificación del dueño de un puerto |
| `internal/health` | Comprobaciones TCP/HTTP y preflight de puertos |
| `internal/logs` | Captura acotada de stdout/stderr y buffer en memoria |
| `internal/journal` | Cola acotada y archivos JSONL con rotación |
| `internal/explorer` | Lectura diferida, búsqueda por nombre y acceso confinado a una raíz |
| `internal/viewer` | Lectura acotada, UTF-8, sanitización, Chroma y caché |
| `internal/diagnostics` | Detección y resolución de referencias de código |
| `internal/tui` | Layout, tema, teclado, mouse y coordinación de operaciones asíncronas |

## Documentos y archivos

Los directorios cargan sus hijos inmediatos al expandirse. Las búsquedas se inician por una acción explícita, producen lotes y respetan el máximo de resultados. Los trabajos incorporan identificadores y contextos para cancelar o descartar resultados obsoletos.

El visor mantiene un documento activo. El texto original y los intervalos de resaltado se conservan separados. La búsqueda opera sobre texto y el renderizado genera las secuencias ANSI controladas. La caché invalida por identidad, tamaño y fecha de modificación. F5 fuerza una lectura nueva.

Las rutas se abren mediante `os.Root`, se comprueba el tipo de archivo y se rechazan escapes de la raíz. Los enlaces se siguen según la configuración. Al abrir un editor externo, DevLauncher valida la ruta y entrega argumentos separados al ejecutable. La resolución posterior corresponde al editor.

## Registros

Los eventos de servicios se envían a una cola acotada desde el buffer en memoria. Un escritor independiente persiste JSONL y rota cada archivo a los 4 MiB. Los descartes por saturación se anotan en el archivo. Los errores de escritura del supervisor aparecen en su snapshot.

Los errores recuperados por Bubble Tea llegan a stderr y el lanzador los persiste. `debug.SetCrashOutput` captura pánicos no recuperados y fallos fatales del runtime en archivos propios de cada componente.
