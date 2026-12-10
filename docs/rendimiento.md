# Rendimiento del explorador y el visor

Las cifras de esta página corresponden a la versión anterior a la separación del supervisor. Con la recuperación de interfaz y supervisor, el ejecutable Windows amd64 mide aproximadamente 16,7 MB y la sesión utiliza tres procesos de DevLauncher. Las mediciones de memoria siguientes describen la versión con un único proceso.

Mediciones locales en Windows amd64, con Go 1.27.0 e Intel Core i7-1360P. Se compiló la misma aplicación antes y después de incorporar el explorador y Chroma.

```powershell
go build -trimpath '-ldflags=-s -w' -o devlauncher.exe ./cmd/devlauncher
go test ./internal/viewer -run '^$' -bench '^BenchmarkPreview$' -benchtime=300ms
```

## Ejecutable

| Compilación | Bytes | MB decimales |
| --- | ---: | ---: |
| Línea base | 9 888 768 | 9,89 |
| Explorador y visor | 13 705 216 | 13,71 |
| Diferencia | 3 816 448 | 3,82 |

La versión con explorador y visor quedó por debajo de la meta de 15 MB. El incremento correspondió principalmente a Chroma, sus definiciones de lenguajes y el motor de expresiones regulares que usan. El ejecutable posterior con supervisor persistente ocupa 16 659 968 bytes, aproximadamente 16,66 MB, y supera esa meta. Sigue pendiente aislar el coste de cada componente incorporado después de la medición inicial.

Se mantuvieron Bubble Tea 2.3.0, Lip Gloss 2.1.1 y Bubbles 2.2.2. Chroma 2.27.0 requiere Go 1.25 y el proyecto conserva Go 1.26 como mínimo. El árbol propio integra lecturas diferidas y conserva la selección al recibir hijos de forma asíncrona. El visor usa Bubbles Viewport. [Bubbles 2.2.2](https://github.com/charmbracelet/bubbles/tree/v2.2.2) · [Chroma 2.27.0](https://github.com/alecthomas/chroma/tree/v2.27.0)

## Memoria residente en Windows

Se ejecutó la TUI dentro de ConPTY y se consultó el *working set* del PID de DevLauncher con `GetProcessMemoryInfo`. Cada fila muestra la mediana de cuatro muestras breves. La medición excluye el proceso de ConPTY y el servicio auxiliar. El directorio grande tenía 2.500 archivos. Los cuatro documentos grandes de Go tenían aproximadamente 246 KB cada uno.

| Escenario | Línea base (MB) | Con el visor (MB) |
| --- | ---: | ---: |
| Inicio inactivo | 18,0 | 22,5 |
| Un servicio auxiliar activo | 19,6 | 23,4 |
| Raíz abierta | — | 24,7 |
| Directorio de 2.500 archivos expandido | — | 25,7 |
| Documento pequeño abierto | — | 27,0 |
| Cuatro aperturas consecutivas cerca del límite | — | 32,2–35,6 |
| Después de cerrar el cuarto documento | — | 35,6 |
| Después de 40 ciclos de apertura y cierre en 155,8 s | — | 37,5 |

La meta de 15 MB residentes queda pendiente. En una ejecución separada, `GODEBUG=gctrace=1` informó aproximadamente 2 MiB de heap vivo después del primer GC, entre 4 y 5 MiB al abrir documentos grandes y 5 MiB después de cerrarlos, con la caché habilitada. El *working set* también incluye código, bibliotecas, pilas y páginas que conserva el runtime. Los MB de memoria residente y los MiB de heap son mediciones distintas.

## Carga del visor

| Documento | Lectura, resaltado y renderizado inicial | Reapertura con caché |
| --- | ---: | ---: |
| Aproximadamente 0,5 KB | 6,1 ms | 0,18 ms |
| Aproximadamente 250 KB | 347 ms | 0,33 ms |

En la muestra de 250 KB se asignaron aproximadamente 94 MB acumulados durante la carga fría. Esa cifra suma las asignaciones transitorias de toda la operación. La caché conserva el texto y los intervalos de color dentro de su presupuesto configurado. El visor delega las lecturas, el resaltado y el ajuste de documentos grandes a trabajo asíncrono. Reducir `viewer.max_file_bytes` o configurar el tema `plain` permite limitar el coste del resaltado.

## Plataformas verificadas

Se ejecutaron las pruebas nativas en Windows y el detector de carreras en Linux amd64 mediante WSL. Se verificó la compilación para macOS arm64. La ejecución nativa en macOS y la sesión de una hora con diez servicios que propone el brief quedan pendientes.
