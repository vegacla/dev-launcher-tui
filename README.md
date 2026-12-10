# DevLauncher TUI

Supervisor de servicios de desarrollo local escrito en Go. Cada proyecto agrupa sus procesos, dependencias, puertos y comprobaciones de salud en un archivo YAML. La TUI muestra el estado y la salida de cada servicio. La CLI puede ejecutar el mismo supervisor en primer plano y emitir eventos JSON.

## Inicio rápido

Requiere Go 1.26 o posterior.

```sh
go build -trimpath -ldflags="-s -w" -o devlauncher ./cmd/devlauncher
./devlauncher init
./devlauncher validate
./devlauncher
```

En Windows, compila con `-o devlauncher.exe` y ejecuta `.\devlauncher.exe`. `init` crea un ejemplo local que imprime un saludo y finaliza con código 0. Para tus servicios, adapta [examples/projects.yaml](examples/projects.yaml) a tus directorios y runtimes. Usa `--config PATH` antes del subcomando para seleccionar otro archivo.

```sh
devlauncher list --json
devlauncher run demo/hello --json
devlauncher --config examples/projects.yaml run natural-commerce
```

`run` acepta un proyecto, un servicio identificado por `proyecto/servicio` o todos los servicios si se omite el objetivo. Emite cambios de estado y logs como líneas JSON con `--json`. Ctrl+C detiene los procesos que administra. El historial de logs se guarda en memoria durante la sesión. Usa `e` para exportar el historial retenido del servicio seleccionado a un archivo JSON en el directorio actual.

## Teclado

| Teclas | Acción |
| --- | --- |
| ↑ / ↓, k / j, PgUp / PgDn | Navegar o desplazar el panel enfocado |
| Enter, Espacio | Iniciar o detener la selección, expandir o contraer el grupo |
| r, a, x | Reiniciar la selección, iniciar todos, detener todos |
| o, c, e | Abrir URL, limpiar logs, exportar logs |
| /, f, g / G | Filtrar logs, alternar seguimiento, ir al principio o al final |
| m | Consultar CPU y RAM del proceso principal del servicio |
| Tab, 1 / 2 / 3 | Cambiar foco, abrir Logs / Details / Diagnostics |
| F5, ? | Recargar configuración, mostrar ayuda |
| q, Ctrl+C | Detener y salir |

## Configuración

- Los directorios de proyecto se resuelven desde el YAML. Los directorios de servicio se resuelven desde el proyecto. `cmd` usa el PATH de DevLauncher o una ruta del servicio si se indica un separador.
- `cmd` y `args` representan un ejecutable y sus argumentos. Si necesitas tuberías o redirecciones, selecciona un intérprete explícitamente. En Windows también se admiten ejecutables por lotes `.cmd` y `.bat` con argumentos sin comillas dobles ni saltos de línea.
- `os.windows`, `os.linux` y `os.darwin` pueden reemplazar `dir`, `cmd`, `args` y variables de `env`.
- `depends_on` acepta IDs del mismo proyecto o claves completas `proyecto/servicio`. Los requisitos arrancan antes que sus dependientes y el apagado aplica el orden inverso. Un reinicio vuelve a iniciar los dependientes que estaban activos.
- `health.type` acepta `none`, `process`, `tcp` y `http`. El TCP admite `host` y requiere `port`. El HTTP requiere `url` y acepta `status` para exigir un código concreto en lugar de cualquier 2xx. Ambos admiten `interval` y `timeout`.
- `ports` declara puertos TCP locales adicionales. El supervisor también deduce el puerto de un healthcheck TCP o HTTP en loopback. Si un puerto está ocupado, conserva el proceso que lo usa.
- `restart: on-failure` vuelve a intentar después de una salida fallida cuando se pudo confirmar la limpieza. La espera aumenta hasta 32 segundos.
- F5 valida el YAML completo antes de aplicarlo. Detén un servicio activo antes de cambiarlo o eliminarlo.
- Los logs retienen por defecto 500 líneas, 64 KiB por servicio y 8 KiB por línea. `defaults.global_log_bytes` fija el presupuesto global estimado, con 4 MiB por defecto.

## Contención y alcance

Windows requiere soporte de Job Objects con asignación al crear el proceso. El cierre del job termina los procesos contenidos. En procesos de consola se intenta Ctrl+Break antes de forzar la terminación. Linux y macOS envían SIGTERM y, si hace falta, SIGKILL al grupo del proceso. En Unix, un proceso puede separarse deliberadamente de su grupo y un cierre abrupto del supervisor puede dejar procesos activos.

El chequeo de puertos detecta conflictos y los healthchecks miden disponibilidad durante una ejecución. Una respuesta TCP o HTTP por sí sola no identifica al dueño del puerto. El control de una instancia abierta mediante IPC queda para una segunda versión. La CLI de esta versión ofrece operaciones sobre configuración y ejecución en primer plano.

El [brief](docs/brief.pdf) describe las metas de tamaño y consumo. Las mediciones prolongadas quedan pendientes.

`goreleaser build --snapshot` permite generar los binarios multiplataforma localmente en `dist/`.
