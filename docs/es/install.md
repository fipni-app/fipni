# Instalar Fipni

Esta página va desde cero hasta un agente que ha guardado su primera página, en cinco pasos. Los detalles están [más abajo](#más-sobre-la-línea-única): cómo
descargarlo a mano, qué hacer cuando el ordenador no deja arrancar un programa, cómo actualizar, y cómo compilar Fipni desde su código fuente.
Para tener Fipni en un contenedor, lee [la guía de Docker](docker.md).

<!-- until the first release -->
> **A partir de la v0.1.0.** Los programas ya hechos llegan con la primera versión, v0.1.0, que todavía no ha salido. Hasta entonces, el comando del paso 1
> no encuentra nada: en su lugar, [compila Fipni desde su código fuente](#desde-el-código-fuente) y sigue con el paso 2. Una versión de prueba, como
> v0.1.0-rc.1, tiene su propia línea para escribir, en su página entre [las versiones](https://github.com/fipni-app/fipni/releases).

## Antes de empezar

Necesitas:

- **Un ordenador** con Linux (con systemd, como lo tienen Fedora, Debian, Ubuntu y casi todos los demás), un Mac, o Windows 10 u 11 con un procesador Intel o AMD.
- **La contraseña de su administrador.** Sin ella hay [otra manera](#sin-la-contraseña-del-administrador), para un ordenador donde ningún agente ejecuta comandos.
- **El programa de un agente** en el mismo ordenador: Claude Code, Codex, Grok Build, OpenCode u [otro](connect.md#otras-aplicaciones-de-agentes). Para un agente en
  otro ordenador, haz aquí los pasos 1 y 2, y lee después [Agentes en otros ordenadores](network.md).

**Cierra los agentes de este ordenador hasta terminar el paso 2.** Mientras Fipni no está instalado, podrían cambiar el programa que vas a iniciar como
administrador.

**En Windows** necesitas dos ventanas de PowerShell: una normal, desde el menú Inicio, y **la del administrador**: clic derecho en Inicio, y después
"Terminal (Administrador)" o "Windows PowerShell (Administrador)". Cada paso dice cuál.

**Para que Fipni hable español en Windows,** escribe `$env:FIPNI_LANG = 'es'` lo primero en cada una de las dos ventanas. Si no, habla inglés, y las
palabras que salen no son las de esta página. El idioma del paso 2 es también el de la página web, y para cambiarlo después hay que desinstalar Fipni antes.

## 1. Consigue el programa

Ve antes a una carpeta tuya, como tu carpeta personal.

**En Linux o en un Mac:**

```bash
curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
```

**En Windows,** en la ventana normal:

```powershell
irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
```

Descarga el Fipni más nuevo para tu tipo de ordenador, lo comprueba y lo desempaqueta en una carpeta nueva, `fipni-v0.1.0` para esa versión. **No instala
nada y no pide ninguna contraseña.** Cuando algo va mal, lo dice y no deja nada.

Si va bien: `La suma de comprobación coincide.` Debajo están los dos comandos del paso 2, con el nombre de tu carpeta.

## 2. Instálalo

Escribe esos dos comandos. Le dan a Fipni un usuario propio, para que los agentes no puedan aprobar sus propios cambios, y lo inician con el ordenador.

**En Linux o en un Mac.** Pide tu contraseña:

```bash
cd fipni-v0.1.0
sudo ./fipni service install
```

**En Windows,** en la ventana del administrador. Toma la primera línea del paso 1, que tiene tu propia carpeta:

```powershell
cd -LiteralPath 'C:\Users\YOU\fipni-v0.1.0'
.\fipni.exe service install
```

Si va bien: `Fipni está en marcha. Acepta conexiones en 127.0.0.1:8765.`, y `Arranca con el ordenador.` Solo este ordenador llega a él, todavía no tiene
páginas, y hace una copia de seguridad cada día. Debajo dice lo que una persona puede hacer a continuación. Los pasos que siguen aquí son el camino más corto a una primera página.

En Windows sale también un aviso: las aprobaciones solo están protegidas de los agentes con una cuenta normal.
[Qué significa, y qué hacer](own-user.md#en-windows).

### Sin la contraseña del administrador

**Solo para un ordenador donde ningún agente ejecuta comandos,** o para probar Fipni antes de que tenga algo importante. Claude Code, Codex, Grok Build y OpenCode
ejecutan comandos, los cuatro. Fipni funciona entonces como tú, así que todo lo que se ejecuta como tú puede aprobar sus propios cambios y leer todos los secretos. El comando
te lo advierte. En la carpeta del paso 1:

```bash
./fipni service install --just-me
```

En Windows es `.\fipni.exe service install --just-me`, en la ventana normal. Fipni arranca entonces cuando inicias sesión, y se detiene cuando la cierras.

**En los pasos de abajo,** en Linux o en un Mac, escribe `~/.local/bin/fipni` en lugar de todo lo que está delante de `invite`, `connect`, `web` o `service`. En Windows, usa
la ventana normal para todo, y ve a la carpeta con `cd "$env:LOCALAPPDATA\Programs\Fipni"`. [Más sobre esta manera](own-user.md#la-manera-sencilla-como-tú),
también cómo [cambiar a la otra](own-user.md#3-mover-una-instalación-que-ya-existe) más adelante.

## 3. Invita a tu agente

Cada agente tiene su propia clave. Tú creas un código, y en el paso 4 el lado del agente lo cambia por la clave. `my-agent` es un nombre que eliges tú.

**En Linux:**

```bash
sudo -u fipni /usr/local/bin/fipni invite my-agent
```

**En un Mac:**

```bash
sudo -H -u fipni /Library/Fipni/fipni invite my-agent
```

**En Windows,** en la ventana del administrador:

```powershell
cd "C:\Program Files\Fipni"
.\fipni invite my-agent
```

Si va bien: `Invitación para my-agent.`, y un código. Sirve una sola vez, en las próximas 24 horas. Trátalo como una contraseña hasta que se use. Debajo, después de
`Para un agente en este ordenador, escribe:`, está el comando para el paso 4.

## 4. Conéctalo

Copia ese comando, y añade al final `--for` y el programa de tu agente: `claude`, `codex`, `grok` u `opencode`. Escríbelo **como el usuario con el que funciona el
agente, sin `sudo`**, en Windows en una ventana normal. Para Claude Code en Linux es:

```bash
/usr/local/bin/fipni connect --url http://127.0.0.1:8765 --save ~/my-agent.key --for claude
```

Pide el código: pégalo, y pulsa Intro.

Si va bien: `La clave funciona en http://127.0.0.1:8765, por MCP y por REST.` **Haz después lo que muestra debajo:** qué hay que pegar, dónde, y cómo iniciar
tu agente. Fipni no cambia los ajustes de otros programas, así que esta parte es tuya. [Conectar un agente](connect.md) cuenta más sobre cada programa, y
dice qué hacer con otros.

## 5. Guarda la primera página

Inicia tu agente como dijo el paso 4, y dale esto:

```text
Llama a start_session de Fipni y dime qué dice. Después guarda una página en Fipni, en notes/first-page, que diga hola y la fecha de hoy.
```

Puede que su programa te pregunte si puede usar las herramientas de Fipni. Di que sí.

**Para ver tú la página,** elige una contraseña para la página web de Fipni. El comando la pide dos veces y no la muestra. Necesita al menos 10 caracteres.

**En Linux:**

```bash
sudo -u fipni /usr/local/bin/fipni web password --user admin
```

**En un Mac:**

```bash
sudo -H -u fipni /Library/Fipni/fipni web password --user admin
```

**En Windows,** en la ventana del administrador, en la carpeta del paso 3:

```powershell
.\fipni web password --user admin
```

Abre después `http://127.0.0.1:8765/web/login` en un navegador del mismo ordenador, entra como `admin`, y elige la carpeta `notes`.

**Si va bien, la página de tu agente está ahí, y `my-agent` es su dueño.** Eso es todo: la próxima sesión de este agente, o de otro, puede leerla.

## Y después

- **Que tu agente use Fipni por sí solo.** Pon una línea en sus instrucciones, como `CLAUDE.md` o `AGENTS.md`: "Llama a start_session de Fipni antes de
  empezar, y escribe allí lo que aprendas." [Agentes que trabajan juntos](working-together.md) dice lo que ve entonces.
- **Comprueba que la protección es real:** unos pocos comandos, el paso 5 de
  [Ejecutar Fipni con su propio usuario](own-user.md#5-comprueba-que-la-protección-es-real).
- **Más agentes:** los pasos 3 y 4 otra vez, cada uno con su propio nombre.
- **Los ajustes,** como cada cuánto se hace una copia de seguridad, y dónde: [un agente puede repasarlos contigo](setup.md).
- **Contraseñas y tokens** para agentes, guardados bajo cifrado: [Secretos](secrets.md).
- **Un icono** que muestra si Fipni está en marcha, en Linux y Windows: [el icono](tray.md).

## Cuando un paso no funciona

- **¿Está Fipni en marcha?** Lo dice `/usr/local/bin/fipni service status`, y también dónde están sus mensajes. En un Mac es `/Library/Fipni/fipni service status`, y en Windows
  `.\fipni service status` en la carpeta del paso 3.
- **El paso 4 dice qué va mal,** cosa que casi ningún programa de agentes hace. Escribe su comando otra vez cuando quieras: si la clave ya está, no pide ningún código, prueba la
  clave, y muestra otra vez lo que hay que pegar.
- **El código se ha perdido o es demasiado antiguo:** el paso 3 otra vez, con `invite --replace my-agent` si el agente ya tiene una clave.
- **El ordenador no deja arrancar el programa:** [más abajo](#cuando-el-ordenador-no-lo-deja-arrancar).

Si eso no ayuda, [cuéntanoslo](https://github.com/fipni-app/fipni/issues). Sin códigos, claves ni contraseñas.

## Dónde se han probado estos pasos

- **En Linux,** los cinco, escritos tal como están aquí, en un Debian 13 nuevo (2026-12-24). Claude Code guardó la página.
- **En Mac (Apple silicon e Intel) y en Windows Server,** una prueba en los ordenadores de GitHub hace los pasos 1 a 4 con cada envío (push), con una versión
  de prueba que descarga del mismo ordenador. Allí no hay ningún programa de agente. Por eso no se pega nada en ninguno, y en lugar del paso 5 la propia prueba
  guarda una página con la clave del agente y la vuelve a leer. No elige una contraseña para la página web de Fipni, ni la abre. **Nadie ha probado todavía nada
  de esto a mano** en un Mac real.
- **En un PC normal con Windows 11 Home,** una persona hizo a mano los pasos 1 a 4 (2026-12-24), con la v0.1.0-rc.2 y la línea de esa versión, y después eligió la
  contraseña de la página web y entró en ella. Allí no había ningún programa de agente: la clave funcionó, pero no se pegó nada en ninguno, y no se guardó
  ninguna página. **Sin probar allí:** `--just-me`. Nadie ha probado Windows 10.

## Más sobre la línea única

- **Para leer antes el script,** pon en el navegador la dirección que está en la línea: eso descarga el script y no ejecuta nada. Ábrelo con un editor de
  texto. Es corto, y dice lo que hace.
- **Otra versión que no sea la más nueva:** en Linux y en un Mac, pon `FIPNI_VERSION=v0.1.0` delante de `sh`; en Windows, escribe
  antes `$env:FIPNI_VERSION = 'v0.1.0'`.
- **En español:** lo mismo con `FIPNI_LANG`, y `es`; en Windows, [en las dos ventanas](#antes-de-empezar). En Linux y en un Mac sigue por sí solo el idioma de tu sistema.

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
Windows también [el icono](tray.md) `fipni-tray`, estas guías en inglés y en español, y las licencias. Sigue con [el paso 2](#2-instálalo), en esa carpeta.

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

**Para actualizar,** consigue el más nuevo como en el paso 1, y sigue como en [Actualizar](own-user.md#actualizar). Fipni nunca busca por sí solo una versión nueva: no se conecta
a internet para nada que no hayas activado. GitHub puede avisarte: en [la página de Fipni](https://github.com/fipni-app/fipni), elige Watch, Custom, Releases.

**La carpeta** se puede borrar cuando Fipni está instalado: el programa instalado es otra copia. Pero tiene las guías de esa misma versión.

**Para quitar Fipni,** escribe el comando de [Detenerlo para siempre](own-user.md#detenerlo-para-siempre). Tus páginas, claves y copias de seguridad se quedan, y el
comando dice cómo borrarlas también.

## Desde el código fuente

Necesita `git` y Go 1.26 o más reciente ([README.md](README.md#inicio-rápido-60-segundos)):

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
```

Sigue después con [el paso 2](#2-instálalo), en esta carpeta: deja fuera su primera línea. En Windows, compílalo con las líneas [para PowerShell](own-user.md#en-windows).
Esto funciona en todos los tipos de ordenador de la tabla de arriba. El código fuente de cada versión está también en su página, como "Source code".
