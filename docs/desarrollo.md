# Desarrollo y verificación

## Entorno

El módulo requiere Go 1.26 o posterior. Las versiones de dependencias están fijadas en [go.mod](../go.mod) y [go.sum](../go.sum). Los servicios configurados necesitan sus propios runtimes y dependencias.

El [YAML de ejemplo](../config/projects.yaml) contiene una tarea de saludo multiplataforma y los ajustes opcionales de la interfaz. Cópialo a `config/projects.local.yaml` y adapta sus proyectos. El archivo local está ignorado por Git. `devlauncher init` también genera un ejemplo mínimo en la ruta seleccionada.

## Compilar

Desde la raíz del repositorio, en Windows.

```powershell
go build -trimpath '-ldflags=-s -w' -o devlauncher.exe ./cmd/devlauncher
.\devlauncher.exe --config config/projects.yaml validate
.\devlauncher.exe --config config/projects.yaml
```

En Linux y macOS, utiliza `-o devlauncher` y ejecuta `./devlauncher`. La configuración de GoReleaser permite generar compilaciones locales para Windows, Linux y macOS en amd64 y arm64 con `goreleaser build --snapshot`.

Al cambiar el código del supervisor, cierra la sesión con `shutdown` y vuelve a abrir la app para ejecutar el binario nuevo. Reemplazar el archivo del ejecutable deja la instancia ya abierta utilizando su código anterior.

## Verificación del código

```powershell
go fmt ./...
go vet ./...
go test ./...
```

En una plataforma con detector de carreras y compilador C disponible.

```sh
go test -race ./internal/session ./internal/tui
```

Las pruebas de integración lanzan el propio ejecutable de pruebas como servicio auxiliar y trabajan en directorios temporales. Las pruebas de sesión verifican RPC, recuperación después de una salida con código 0, reconexión, estado deseado y apagado explícito. Otra prueba provoca un pánico en un subproceso y comprueba que el archivo incluye su stack trace.

Las pruebas de TUI verifican teclado, mouse, layout, resultados obsoletos, referencias desde un proceso real y apertura del editor con argumentos separados. Las pruebas del explorador y del visor comprueban rutas, enlaces, límites, UTF-8, búsqueda y caché.

La compilación y las suites anteriores operan sobre DevLauncher y sus auxiliares. El comando `validate` revisa la configuración sin iniciar sus proyectos.

## Diagnosticar un cierre

Obtén el directorio de la configuración afectada.

```powershell
$sessionLogs = .\devlauncher.exe --config config/projects.yaml log-dir
Get-Content -LiteralPath (Join-Path $sessionLogs 'launcher.jsonl') -Tail 30
Get-Content -LiteralPath (Join-Path $sessionLogs 'services.jsonl') -Tail 30
Get-ChildItem -LiteralPath $sessionLogs -Filter '*-crash-*.log'
```

`interface-crash` identifica una salida anormal de la interfaz. `host-recovery` registra que el lanzador perdió conexión con el supervisor. `restore-error` señala un fallo al restaurar un servicio. `dropped` indica saturación de la cola de escritura.

Un archivo `*-crash-*.log` se crea al iniciar el componente y contiene una cabecera. Revisa si hay un pánico o stack trace después de esa cabecera para determinar si contiene evidencia de un fallo.

Los logs de servicio pueden contener datos de las aplicaciones administradas. Para compartir un diagnóstico, revisa el contenido de los archivos elegidos. `endpoint.json` contiene la credencial local de la sesión.

## Alcance verificado

Durante esta implementación se ejecutaron pruebas nativas en Windows, pruebas con detector de carreras en Linux mediante WSL y compilación para macOS arm64. Una prueba manual con ConPTY verificó la recuperación después de terminar la interfaz, un servicio y el supervisor desde fuera.

La ejecución nativa en macOS, una sesión de una hora con diez servicios y nuevas mediciones de memoria para el diseño de tres procesos siguen pendientes. Las [mediciones conservadas](rendimiento.md) indican la versión y el entorno correspondientes.
