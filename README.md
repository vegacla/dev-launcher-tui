# DevLauncher TUI

Supervisor de servicios de desarrollo local escrito en Go. Cada proyecto agrupa sus procesos, dependencias, puertos y comprobaciones de salud en un archivo YAML. La TUI permite administrar los servicios, inspeccionar sus logs y abrir archivos de código en modo de solo lectura. La CLI puede ejecutar el mismo supervisor en primer plano y emitir eventos JSON.

La [documentación](docs/README.md) reúne arquitectura, desarrollo y mediciones. La [base de conocimiento](docs/knowledge/README.md) conserva aprendizajes de implementación y diagnóstico con referencias al código.

## Inicio rápido

Requiere Go 1.26 o posterior.

```sh
go build -trimpath -ldflags="-s -w" -o devlauncher ./cmd/devlauncher
./devlauncher init
./devlauncher validate
./devlauncher
```

En Windows, compila con `-o devlauncher.exe` y ejecuta `.\devlauncher.exe`. `init` crea un ejemplo local que imprime un saludo y finaliza con código 0. Para tus servicios, adapta [config/projects.yaml](config/projects.yaml) a tus directorios y runtimes. Usa `--config PATH` antes del subcomando para seleccionar otro archivo.

```sh
devlauncher list --json
devlauncher run demo/hello --json
devlauncher --config config/projects.yaml run demo/hello
```

`run` acepta un proyecto, un servicio identificado por `proyecto/servicio` o todos los servicios si se omite el objetivo. Emite cambios de estado y logs como líneas JSON con `--json`. Ctrl+C detiene los procesos que administra. Usa `e` para exportar el historial retenido del servicio seleccionado a un archivo JSON en el directorio actual.

## Recuperación y registros

Al abrir la TUI, el mismo ejecutable crea un supervisor en segundo plano y una interfaz independiente. Un lanzador vigila ambos procesos. Si la interfaz falla o es terminada desde fuera, el lanzador vuelve a abrirla y se reconecta al supervisor. Los servicios continúan ejecutándose. El lanzador admite cinco reintentos con esperas de uno a cinco segundos. Una ejecución de interfaz que dure más de un minuto reinicia el contador de fallos. Si se agotan los reintentos, se informa el error y los servicios siguen bajo supervisión. Vuelve a abrir la app para reconectar.

Si el supervisor falla mientras el lanzador sigue activo, se inicia otro y se intenta restaurar la lista de servicios que debían estar activos. En Windows, los Job Objects limpian los procesos del supervisor anterior. En Unix, una terminación abrupta puede dejar procesos vivos y el nuevo supervisor informa los conflictos de puertos que encuentre.

Salir con `q` o `Ctrl+C` solicita el apagado de los servicios. Cerrar la terminal o terminar el lanzador de forma abrupta deja el supervisor independiente en ejecución. Puedes reconectar abriendo la app con el mismo YAML, o detener esa sesión con el comando siguiente.

```powershell
.\devlauncher.exe --config config/projects.yaml shutdown
.\devlauncher.exe --config config/projects.yaml log-dir
```

`log-dir` muestra el directorio de registros de esa configuración. En Windows está bajo `%LOCALAPPDATA%\DevLauncher\<sesión>`. Incluye salida y eventos de servicios en `services.jsonl`, reinicios y errores de interfaz en `launcher.jsonl`, errores por componente en `*-errors.jsonl` y trazas de pánico del runtime en `*-crash-*.log`. Los JSONL rotan a los 4 MiB y conservan una copia anterior. Se conservan hasta cinco archivos de fallos por componente. Una cola acotada evita bloquear la captura de servicios si el disco es lento y registra las líneas descartadas.

El reinicio de un servicio depende de `restart`. `always` recupera cualquier salida no solicitada, incluido el código 0. `on-failure` recupera salidas con error y `never` conserva el comportamiento de tareas que finalizan. Usa `always` para servicios de larga duración. El YAML de ejemplo usa `never` para una tarea que finaliza. La espera entre intentos aumenta hasta 32 segundos. Una orden explícita de detener cancela los intentos pendientes.

Los registros de una terminación forzada muestran la pérdida de la interfaz o del supervisor y su recuperación. La identidad del proceso que ordenó la terminación requiere auditoría del sistema operativo.

## Servicios, código y diagnósticos

Pulsa `1` para administrar los servicios, `2` para explorar el proyecto seleccionado y `3` para ver los diagnósticos y las referencias recientes de ese proyecto. En Code, el explorador ocupa la izquierda y el visor la derecha. Cada archivo reemplaza al anterior. En una terminal estrecha, `Tab` alterna entre los paneles. `b` muestra u oculta los logs del servicio en Code. En una selección de proyecto, Code muestra inicialmente los logs del primer servicio.

Para ir de un log al código, selecciona el servicio, enfoca Logs con `Tab`, selecciona la línea con `j` / `k` y pulsa `Enter`. También puedes abrir referencias desde Diagnostics. Si hay varias referencias o archivos candidatos, la TUI ofrece una selección. `Esc` vuelve al contexto de origen y conserva la selección, el filtro y el seguimiento del log.

Con el mouse puedes cambiar de modo y de panel, seleccionar servicios, expandir directorios y abrir archivos. La rueda desplaza el panel bajo el puntero. En Logs, un clic selecciona la línea y un doble clic abre su referencia. En Services, un doble clic sobre el nombre de un servicio o proyecto lo inicia o detiene. La flecha de un proyecto lo expande o contrae con un clic. Pulsa **F2** para desactivar o volver a activar la captura del mouse.

En Services, el marco en verde indica el foco. Usa **[** y **]** o las flechas junto al título del panel para alternar entre Logs, Details y Diagnostics. Los enlaces subrayados en los logs se pueden abrir con **Enter** o doble clic. Pulsa **m** sobre un servicio activo para añadir una muestra de CPU y RAM al historial de esa ejecución.

### Servicios

| Teclas | Acción |
| --- | --- |
| ↑ / ↓, k / j, PgUp / PgDn | Navegar o desplazar el panel enfocado |
| Enter, Espacio | Iniciar o detener la selección, expandir o contraer el grupo |
| r, a, x | Reiniciar la selección, iniciar todos, detener todos |
| o, c, e | Abrir URL, limpiar logs, exportar logs |
| /, f, g / G | Filtrar logs, alternar seguimiento, ir al principio o al final |
| m | Consultar CPU y RAM del proceso principal del servicio |
| Tab, Shift+Tab | Cambiar foco entre servicios y panel |
| `[` / `]` | Cambiar entre Logs, Details y Diagnostics del panel |
| Enter en Logs | Abrir una referencia de la línea seleccionada |
| F5, ? | Recargar configuración, mostrar ayuda |
| q, Ctrl+C | Detener y salir |

### Explorador y visor

| Contexto | Teclas | Acción |
| --- | --- | --- |
| Code | Tab / Shift+Tab, b, p | Cambiar foco, mostrar logs, alternar raíz de proyecto o servicio |
| Explorador | j / k, h / l, Enter | Seleccionar, contraer o expandir, abrir |
| Explorador | /, Esc, . | Buscar archivos por nombre, cancelar, mostrar u ocultar archivos ocultos |
| Explorador | y / Y | Enviar la ruta relativa o absoluta al portapapeles de una terminal compatible con OSC 52 |
| Visor | j / k, h / l, PgUp / PgDn, g / G | Desplazar por línea, columna o página, ir al inicio o al final |
| Visor | /, n / N, s, : | Buscar texto literal, avanzar o retroceder entre coincidencias, cambiar sensibilidad a mayúsculas, ir a línea |
| Visor | w, #, d | Alternar ajuste de línea, alternar numeración, cerrar el archivo |
| Explorador y visor | e, F5 | Abrir el archivo en el editor configurado, recargar el contexto de Code |

## Configuración

El ejemplo versionado está en [config/projects.yaml](config/projects.yaml). Cópialo a `config/projects.local.yaml` para personalizarlo. Este archivo local está ignorado por Git. La configuración por defecto sigue siendo `projects.yaml` en el directorio actual.

```powershell
Copy-Item config/projects.yaml config/projects.local.yaml
.\devlauncher.exe --config config/projects.local.yaml
```

- Los directorios de proyecto se resuelven desde el YAML. Los directorios de servicio se resuelven desde el proyecto. `cmd` usa el PATH de DevLauncher o una ruta del servicio si se indica un separador.
- `cmd` y `args` representan un ejecutable y sus argumentos. Si necesitas tuberías o redirecciones, selecciona un intérprete explícitamente. En Windows también se admiten ejecutables por lotes `.cmd` y `.bat` con argumentos sin comillas dobles ni saltos de línea.
- `os.windows`, `os.linux` y `os.darwin` pueden reemplazar `dir`, `cmd`, `args` y variables de `env`.
- `depends_on` acepta IDs del mismo proyecto o claves completas `proyecto/servicio`. Los requisitos arrancan antes que sus dependientes y el apagado aplica el orden inverso. Un reinicio vuelve a iniciar los dependientes que estaban activos.
- `health.type` acepta `none`, `process`, `tcp` y `http`. El TCP admite `host` y requiere `port`. El HTTP requiere `url` y acepta `status` para exigir un código concreto en lugar de cualquier 2xx. Ambos admiten `interval` y `timeout`.
- `ports` declara puertos TCP locales adicionales. El supervisor también deduce el puerto de un healthcheck TCP o HTTP en loopback. Si un arranque falla por un puerto ocupado y DevLauncher identifica un único proceso que escucha, muestra su PID y nombre. Pulsa `y` para detenerlo y reintentar el arranque, o `n` para cancelar.
- `restart: always` vuelve a intentar después de una salida no solicitada cuando se pudo confirmar la limpieza. `on-failure` limita ese comportamiento a las salidas con error. La espera aumenta hasta 32 segundos.
- F5 en Services valida el YAML completo antes de aplicarlo. Detén un servicio activo antes de cambiarlo o eliminarlo. En Code vuelve a leer el árbol y el archivo abierto.
- Los logs retienen por defecto 500 líneas, 64 KiB por servicio y 8 KiB por línea. `defaults.global_log_bytes` fija el presupuesto global estimado, con 4 MiB por defecto.

### Ajustes del explorador y el visor

Los campos nuevos son opcionales. El [YAML de ejemplo](config/projects.yaml) incluye una configuración ilustrativa.

```yaml
explorer:
  show_hidden: false
  follow_symlinks: false
  search:
    max_results: 200
viewer:
  theme: devlauncher-dark
  line_numbers: true
  word_wrap: false
  max_file_bytes: 262144
  cache:
    max_files: 3
    max_bytes: 2097152
  editor:
    cmd: code
    args: ["--goto", "{file}:{line}:{column}"]
ui:
  initial_mode: services
  theme: auto
  explorer:
    width_percent: 30
  logs:
    visible_in_code_mode: false
    height_percent: 25
```

- `explorer.exclude` reemplaza las exclusiones predeterminadas por nombres de directorio. Con `[]` se quitan todas. `explorer.sort` admite `directories_first` y `alphabetical`. Al desactivar el modo alfabético se conserva el orden determinista por nombre exacto.
- Los enlaces y junctions aparecen identificados con `@`. Con `follow_symlinks: true`, el recorrido sigue destinos dentro de la raíz y descarta ciclos.
- El visor admite UTF‑8 y UTF‑8 con BOM. Lee hasta `viewer.max_file_bytes` y marca las vistas parciales. La caché comprueba identidad, tamaño y fecha de modificación al volver a abrir un archivo. Pulsa F5 para comprobar cambios mientras el archivo está abierto.
- `ui.theme` admite `auto` (según el fondo de la terminal), `dark` y `light`. `viewer.theme: plain` muestra texto plano. `ui.ascii: true` usa símbolos básicos en la interfaz. Ambas opciones preservan el texto Unicode de los archivos.
- El editor se inicia tras pulsar `e`. Los argumentos admiten `{file}`, `{line}` y `{column}`. Para Vim o Neovim en la misma terminal, configura `viewer.editor.interactive: true`. En Windows, puedes indicar la ruta al `.exe` del editor.
- `diagnostics.source_references` permite activar la detección y seleccionar lenguajes. Las referencias relativas se buscan en el directorio del servicio y el del proyecto. Las referencias absolutas deben quedar dentro de una de esas raíces.

## Contención y alcance

Windows requiere soporte de Job Objects con asignación al crear el proceso. El cierre del job termina los procesos contenidos. En procesos de consola se intenta Ctrl+Break antes de forzar la terminación. Linux y macOS envían SIGTERM y, si hace falta, SIGKILL al grupo del proceso. En Unix, un proceso puede separarse deliberadamente de su grupo y un cierre abrupto del supervisor puede dejar procesos activos.

El chequeo de puertos detecta conflictos y los healthchecks miden disponibilidad durante una ejecución. El diálogo de liberación consulta los puertos TCP en escucha del sistema operativo y vuelve a comprobar el dueño antes de detenerlo. La interfaz se comunica con su supervisor mediante RPC autenticado en un puerto TCP de loopback asignado por el sistema operativo. El descriptor de conexión y la credencial se guardan en el directorio de la sesión. El binario también ofrece ejecución en primer plano mediante `run`.

El [brief](docs/brief.pdf) describe las metas de tamaño y consumo. La [medición del explorador y el visor](docs/rendimiento.md) compara el binario y la memoria antes y después de la implementación.

`goreleaser build --snapshot` permite generar los binarios multiplataforma localmente en `dist/`.
