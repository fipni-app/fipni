# Conseguir Fipni

Esta página trata de cómo llevar el programa a tu ordenador. Cómo se instala después, para que funcione por sí solo y las
aprobaciones sean de verdad, está en [Ejecutar Fipni con su propio usuario](own-user.md). Para un contenedor, lee [la guía de Docker](docker.md).

<!-- until the first release -->
> **A partir de la v0.1.0.** Los programas ya hechos llegan con la primera versión, v0.1.0, que todavía no ha salido. Hasta entonces, los
> comandos de las dos primeras partes no encuentran nada: [compila Fipni desde su código fuente](#desde-el-código-fuente).

## Con una línea

Sirve para Linux, para Mac, y para Windows 10 y 11 con un procesador Intel o AMD. Ve antes a una carpeta tuya, como tu carpeta personal.

**En Linux o en un Mac:**

```bash
curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
```

**En Windows,** en una ventana normal de PowerShell:

```powershell
irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
```

Descarga el Fipni más nuevo para tu tipo de ordenador, lo comprueba y lo desempaqueta en una carpeta nueva, `fipni-v0.1.0` para
esa versión. **No instala nada y no pide ninguna contraseña.** Si todo va bien, dice `La suma de comprobación coincide`, y debajo están los dos comandos que
instalan Fipni, para que los escribas tú. Son el paso 1 de [la guía siguiente](own-user.md#1-instala), o en Windows de [su propia parte](own-user.md#en-windows).

Cuando algo va mal, lo dice y no deja nada.

- **Para leer antes el script,** pon en el navegador la dirección que está en la línea: eso descarga el script y no ejecuta nada. Ábrelo con un editor de
  texto. Es corto, y dice lo que hace.
- **Otra versión que no sea la más nueva:** en Linux y en un Mac, pon `FIPNI_VERSION=v0.1.0` delante de `sh`; en Windows, escribe
  antes `$env:FIPNI_VERSION = 'v0.1.0'`.
- **En español:** lo mismo con `FIPNI_LANG`, y `es`. En Linux y en un Mac sigue por sí solo el idioma de tu sistema.

## A mano

En [la página de las versiones](https://github.com/fipni-app/fipni/releases), descarga el archivo para tu ordenador y el archivo
`SHA256SUMS`:

| Tu ordenador | El archivo, para la v0.1.0 |
|---|---|
| Linux, Intel o AMD | `fipni-v0.1.0-linux-amd64.tar.gz` |
| Linux, ARM de 64 bits, como una Raspberry Pi 4 o 5 | `fipni-v0.1.0-linux-arm64.tar.gz` |
| Mac con Apple silicon (M1 o más nuevo) | `fipni-v0.1.0-macos-arm64.tar.gz` |
| Mac con procesador Intel | `fipni-v0.1.0-macos-amd64.tar.gz` |
| Windows, Intel o AMD | `fipni-v0.1.0-windows-amd64.zip` |

Compruébalo, en la carpeta con los dos archivos. En Linux:

```bash
sha256sum -c --ignore-missing SHA256SUMS
```

En un Mac:

```bash
shasum -a 256 -c --ignore-missing SHA256SUMS
```

Si va bien, sale el nombre del archivo y `OK` (o `La suma coincide`). La lista tiene una línea para el archivo de cada ordenador, y
`--ignore-missing` deja fuera los que no has descargado. En PowerShell, compara lo que muestra esto con la línea en `SHA256SUMS`; las mayúsculas no importan:

```powershell
Get-FileHash .\fipni-v0.1.0-windows-amd64.zip
```

Después, desempaquétalo: `tar -xzf` y el nombre del archivo, o en Windows clic derecho y "Extraer todo". En la carpeta están el programa, en Linux y
Windows también [el icono](tray.md) `fipni-tray`, estas guías en inglés y en español, y las licencias.

## Qué demuestra la comprobación, y qué no

La **suma de comprobación** es un número que se calcula a partir de cada byte de un archivo. Si un byte cambia por el camino, sale otro número. Así se descubre una
descarga dañada, o que alguien ha cambiado por el camino.

- **No sirve contra quien pueda cambiar la propia versión publicada,** como un ladrón de nuestra cuenta de GitHub: cambiaría también la
  lista.
- **Entre la descarga y la instalación, el programa está en tu carpeta.** Todo lo que se ejecuta como tú, también los agentes, puede cambiarlo ahí, y tú
  lo inicias después como administrador. Detén los agentes de ese ordenador hasta que esté instalado. Lo mismo vale para un Fipni que compilas tú.

## Cuando el ordenador no lo deja arrancar

Los programas **no están firmados**: una firma que acepten Apple y Microsoft cuesta dinero cada año. Lo que se ha descargado con la línea
de arriba no se bloquea por eso en un Mac, ni en la mayoría de los ordenadores con Windows. Lo que se descarga **con un navegador** recibe una marca, "de internet":

- **En un Mac** dice que Apple no puede comprobar el programa, y no lo inicia. Quita la marca, en la carpeta desempaquetada:
  `xattr -d com.apple.quarantine fipni`.
- **En Windows,** quita la marca antes de desempaquetar: clic derecho en el archivo zip, Propiedades, y marca "Desbloquear".
- **Smart App Control** (Control inteligente de aplicaciones), una parte de algunos ordenadores con Windows 11, puede bloquear cualquier programa sin firma, venga por donde venga, y no tiene un botón
  de "ejecutar de todas formas". La configuración de Windows dice si está activado: busca "Control inteligente de aplicaciones". En ese caso, Fipni solo funciona en ese ordenador si se
  desactiva, para todos los programas. No lo aconsejamos: usa otro ordenador, o [un contenedor](docker.md).

No hemos probado estas tres cosas nosotros; vienen de lo que escriben Apple, Microsoft y otros.

## Actualizar, y deshacerse de él

**Para actualizar,** consigue el más nuevo de la misma manera, y sigue como en [Actualizar](own-user.md#actualizar). Fipni nunca busca por sí solo una versión nueva: no se conecta
a internet para nada que no hayas activado. GitHub puede avisarte: en [la página de Fipni](https://github.com/fipni-app/fipni), elige Watch, Custom, Releases.

**La carpeta** se puede borrar cuando Fipni está instalado: el programa instalado es otra copia. Pero tiene las guías de esa misma versión.

## Desde el código fuente

Necesita `git` y Go 1.26 o más reciente ([README.md](README.md#inicio-rápido-60-segundos)):

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
```

Esto funciona en todos los tipos de ordenador de la tabla de arriba. El código fuente de cada versión está también en su página, como "Source code".
