# Icono de DevLauncher

`devlauncher.png` es el diseño original. `devlauncher.ico` contiene tamaños de 16, 24, 32, 48, 64, 128 y 256 píxeles y se usa en el acceso directo de Windows.

Diseño generado con la herramienta integrada de imágenes. El prompt describe una terminal geométrica sobre una baldosa oscura, un chevron verde menta, un cursor y un triángulo de arranque cian, sin texto y con transparencia exterior.

El recurso `cmd/devlauncher/icon_windows_amd64.syso` incorpora el icono al ejecutable Windows amd64. Go lo enlaza automáticamente al compilar para esa plataforma. Para regenerarlo desde esta carpeta con LLVM y el conversor de recursos de .NET Framework instalados:

```powershell
llvm-rc /fo devlauncher.res devlauncher.rc
& "$env:WINDIR\Microsoft.NET\Framework64\v4.0.30319\cvtres.exe" /nologo /machine:x64 /out:../cmd/devlauncher/icon_windows_amd64.syso devlauncher.res
llvm-objcopy --strip-symbol=@comp.id --strip-symbol=@feat.00 '--remove-section=.debug$S' ../cmd/devlauncher/icon_windows_amd64.syso
Remove-Item -LiteralPath devlauncher.res
```

El recurso compilado está versionado para que la compilación habitual no requiera esas herramientas. Las demás plataformas no utilizan este recurso.
