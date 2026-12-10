# Windows y procesos

Observaciones del 10 de diciembre de 2026 en Windows amd64.

## Un título inicial puede ser sobrescrito por un servicio

Durante las primeras versiones, la TUI establecía `View.WindowTitle` y el nombre de la pestaña cambiaba al levantar un servicio. Los procesos compartían consola y podían modificar el título mediante la API nativa.

Se reprodujo con un servicio auxiliar PowerShell que asignaba otro valor a `WindowTitle`. La actualización nativa del título lo restauró. Al separar el supervisor, se eligió una consola oculta propia para sus procesos. La TUI conserva la actualización del título cuando observa que cambió.

Al cambiar la forma de crear procesos en Windows, comprobar el título después de iniciar servicios y al cerrar la TUI. El resultado depende también de que la terminal permita títulos de aplicación. La reproducción con ConPTY y la implementación están en [title_windows.go](../../internal/tui/title_windows.go) y [lock_windows.go](../../internal/session/lock_windows.go).

## Un bind de preflight puede pasar con un listener existente

La prueba de recuperación de puertos falló inicialmente en Windows cuando el auxiliar ya escuchaba en una dirección específica. El intento de bind sobre la dirección comodín podía tener éxito, así que el supervisor alcanzaba el arranque del segundo proceso.

Se añadió una consulta de los listeners TCP de IPv4 e IPv6 antes del bind en Windows. La prueba vuelve a verificar la identificación del PID, la cancelación y el arranque posterior a la liberación.

Cuando se modifique el preflight, reproducir el caso con un listener real de loopback. La cobertura está en [port_recovery_test.go](../../internal/tui/port_recovery_test.go) y la lectura nativa en [ports_windows.go](../../internal/process/ports_windows.go).

## Un PID requiere identidad y una segunda comprobación

Entre mostrar un dueño de puerto y confirmar la detención pueden terminar procesos o cambiar listeners. Guardar solo el número deja una decisión desactualizada.

La implementación Windows conserva la fecha de creación y vuelve a comprobar el dueño del puerto. La terminación se realiza con el handle del proceso validado. Linux utiliza un pidfd. macOS vuelve a comprobar el proceso y el puerto antes de enviar la señal, con las limitaciones propias de la terminación por PID.

La recuperación debe usar la identidad capturada al presentar la confirmación. La evidencia está en los adaptadores [de procesos](../../internal/process/ports.go) y en la prueba de recuperación de puertos.

## Cambiar un puerto afecta a consumidores y comandos de arranque

Lista y Gestión de Mantenimiento compartían el puerto 8000. Cambiar solamente el YAML habría dejado el proxy de Lista apuntando al backend anterior. Se alinearon el comando PHP, el proxy, la configuración de Playwright y las instrucciones del proyecto.

Natural Commerce además conservaba la estructura ficticia del brief. La inspección del proyecto real mostró una aplicación Clojure que reúne SARA y MARCO en un proceso, arrancado mediante `sara.ps1`. Se corrigió el YAML según esa estructura.

Al incorporar proyectos, contrastar los scripts y proxies reales antes de completar el YAML. La configuración resultante se comprobó con `validate` y `list --json` sin iniciar esos proyectos.
