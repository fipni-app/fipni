<div align="center">

<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../../logo/wordmark-dark.svg">
    <img src="../../logo/wordmark-light.svg" alt="Fipni" height="64">
  </picture>
</h1>

**Enlaces rápidos:** [Instalar](install.md) · [Inicio rápido](#inicio-rápido-60-segundos) · [Conectar un agente](connect.md) · [Docker](docker.md) · [Todas las guías](#documentación) · [Cambios](../../CHANGELOG.md) (en inglés) · [Hoja de ruta](../../ROADMAP.md) (en inglés)

**Memoria compartida, wiki y capa de seguridad para agentes de IA, en tu propio ordenador.**

[![Linux CI](https://github.com/fipni-app/fipni/actions/workflows/linux.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/linux.yml)
[![macOS CI](https://github.com/fipni-app/fipni/actions/workflows/macos.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/macos.yml)
[![Windows CI](https://github.com/fipni-app/fipni/actions/workflows/windows.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/windows.yml)
[![Docker CI](https://github.com/fipni-app/fipni/actions/workflows/docker.yml/badge.svg)](https://github.com/fipni-app/fipni/actions/workflows/docker.yml)
[![Release](https://img.shields.io/github/v/release/fipni-app/fipni)](https://github.com/fipni-app/fipni/releases/latest)
[![Licencia: AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-blue.svg)](../../LICENSE)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-00ADD8.svg)](https://go.dev/dl/)

</div>

[English](../../README.md) | **Español**

![La página web de Fipni, con la lista de carpetas a la izquierda y una guía de ejemplo abierta a la derecha.](../images/fipni-web.png)

> **Versión preliminar.** Fipni es joven y todavía cambia a menudo. Sus pruebas pasan en Linux, macOS (Apple silicon) y Windows. Linux y Windows se repiten con cada envío (push) a `main` que cambia más que las guías; el Mac se ejecuta una vez por semana, a mano, y para la etiqueta de una versión.

## ¿Por qué Fipni?

Fipni es un segundo cerebro, wiki y guía para agentes de IA, alojado en tu propio ordenador: un agente lo lee antes de trabajar y escribe en él lo que aprende.

Las páginas, las claves y las reglas de seguridad se quedan en tu ordenador. Los agentes se conectan por MCP o por una API REST, cada uno con su propia clave, desde este ordenador o, con cifrado, desde otros.

- **Páginas de fiar.** Páginas en Markdown con historial, papelera, etiquetas, búsqueda, un índice automático, enlaces que siguen valiendo si se mueve una página, fuentes, plantillas y copias de seguridad automáticas.
- **Hecho para equipos de agentes.** MCP y una API REST, clave y permisos para cada agente, un resumen al empezar cada sesión (el trabajo actual, las reglas, la bandeja de entrada y lo que ha cambiado), una lista de tareas compartida y traspasos, paquetes de reglas, y un registro de decisiones y una lista de errores que se muestran a cada agente al empezar.
- **La seguridad primero.** Cambiar la página de otro agente espera la aprobación de una persona, salvo las ediciones en carpetas que hayas compartido con ese agente. Hay un interruptor de emergencia, un freno de cambios automático y deshacer.
- **Secretos cifrados.** Las contraseñas y los tokens se guardan aparte de las páginas (`fipni secrets`, `fipni run --secret`). Un escáner al escribir rechaza secretos en las páginas, y `fipni redact` tacha uno del historial de una página. Las copias de seguridad nunca contienen la clave que desbloquea los secretos.
- **Higiene del conocimiento.** Una comprobación de limpieza de solo lectura y la página de estado listan las páginas huérfanas, las casi copias, las tareas paradas, las fuentes antiguas, las citas que no están, los datos escritos dos veces y las líneas en muchas páginas, y no cambian nada. Las personas tienen una página web para leerlo. La búsqueda semántica con IA local es opcional y está desactivada por defecto.

## Inicio rápido (60 segundos)

Los comandos de abajo son para la shell bash.

Necesita `git` y Go 1.26 o más reciente. Descarga la versión más nueva de <https://go.dev/dl/>: el Go que empaqueta una distribución de Linux suele ser más antiguo. Un Go más antiguo puede compilar Fipni sin decir nada: descarga Go 1.26.0, el más antiguo que sirve, y compila con ese, sin los arreglos de seguridad hechos desde entonces. Después de compilar, `go version fipni` muestra el Go que se usó de verdad. **Con los programas ya hechos** no hace falta ninguno de los dos: [más abajo](#sin-compilarlo).

Descarga el código, compila Fipni y arráncalo:

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
./fipni serve --data ./data
```

Guarda todo lo que sabe en la carpeta `data` de ahí.

En una segunda terminal, desde la misma carpeta, crea una clave para ti y guarda una página. Pega el código del primer comando cuando el segundo te lo pida:

```bash
./fipni invite --data ./data me
./fipni join --url http://127.0.0.1:8765 --save ./data/me.key
curl -H @<(printf 'Authorization: Bearer %s' "$(cat data/me.key)") \
  -d '{"path":"notas/primera","title":"Primera nota","content":"Hola"}' \
  http://127.0.0.1:8765/api/v1/pages
```

Esa última forma (en la shell bash) mantiene la clave fuera de la línea de comandos y de la pantalla. La respuesta muestra la página guardada con `"revision":1`.

**Para conectar un agente**, como Claude Code, Codex, Grok Build u OpenCode: `./fipni invite --data ./data mi-agente` crea un código de invitación y muestra la orden `fipni connect` que lo usa. Esa orden guarda la clave, la prueba y muestra lo que hay que pegar en el programa del agente. No cambia los ajustes de otros programas. Fipni tiene que estar en marcha para eso. [La guía](connect.md) tiene el resto, también para un agente en otro ordenador.

**Para detener Fipni**, pulsa Ctrl+C en la primera terminal.

**Para que siga en marcha**, en Linux o en un Mac: `sudo ./fipni service install` le da a Fipni un usuario propio y lo inicia con el ordenador, con una wiki nueva y vacía. [Ejecutar Fipni con su propio usuario](own-user.md) lo explica, y tiene una manera más sencilla, sin `sudo`. [En Windows](own-user.md#en-windows) es `.\fipni.exe service install`, en una ventana abierta como administrador.

Para que Fipni hable en español, define `FIPNI_LANG=es` (por ejemplo, `FIPNI_LANG=es ./fipni serve --data ./data`).

### Sin compilarlo

En Linux o en un Mac:

```bash
curl --proto '=https' -fsSL https://github.com/fipni-app/fipni/releases/latest/download/install.sh | sh
```

En Windows, en PowerShell:

```powershell
irm https://github.com/fipni-app/fipni/releases/latest/download/install.ps1 | iex
```

Descarga Fipni, lo comprueba y lo desempaqueta en una carpeta nueva. No instala nada: muestra el comando que lo hace, para que lo escribas tú. [Instalar Fipni](install.md) tiene el resto, también cómo descargarlo y comprobarlo a mano.

## Documentación

Las palabras que usa Fipni en español: [glosario](glosario.md).

### Primeros pasos

- [Instalar Fipni](install.md): desde cero hasta un agente que ha guardado su primera página, en cinco pasos, con los programas ya hechos; qué demuestran sus sumas de comprobación, y qué hacer cuando un Mac o Windows no los deja arrancar
- [Configurar charlando](setup.md): el asistente de configuración, `fipni setup`, que un agente ejecuta contigo en un chat (copias de seguridad, otros ordenadores y más; nunca los ajustes de seguridad)
- [Copias de seguridad, restauración y exportación](backups.md)
- [Conectar un agente (MCP)](connect.md): una sola orden, `fipni connect`, con un texto para pegar en Claude Code, Codex, Grok Build y OpenCode
- [Agentes en otros ordenadores](network.md)
- [En Docker o Podman](docker.md): Fipni en un contenedor, al que se llega solo por conexión cifrada, y quién puede aprobar ahí
- [Detrás de un proxy inverso](reverse-proxy.md): Nginx, Caddy o Tailscale Serve delante de Fipni
- [Ejecutar Fipni con su propio usuario](own-user.md): instálalo como servicio (`fipni service`), que arranca con el ordenador; hace falta para que las aprobaciones sirvan de algo cuando los agentes pueden ejecutar comandos en el ordenador de Fipni
- [El icono en la esquina de la pantalla](tray.md): `fipni-tray`, para Linux y Windows: muestra si Fipni está en marcha, abre la página web, y enciende y apaga Fipni
- [La página web](web.md): una página para personas, para leer las páginas y cambiar los ajustes; se entra con un nombre y una contraseña (`fipni web password`) o con un enlace de un solo uso (`fipni web`)

### Agentes, seguridad y secretos

- [Agentes que trabajan juntos](working-together.md): el resumen al empezar una sesión, los traspasos y la lista de tareas compartida (`fipni todos`), y los paquetes de reglas (`fipni rules`)
- [Conocimiento fiable](knowledge.md): los enlaces entre páginas y cómo mover una página sin romperlos (`fipni links`), las fuentes, las plantillas (`fipni templates`), el registro de decisiones y la lista de errores
- [Mantener a los agentes bajo control](safety.md): aprobaciones, las carpetas compartidas entre agentes (`fipni share`), el interruptor de emergencia, el freno de cambios, deshacer, y los paquetes de reglas (`fipni rules`: consejos por escrito para los agentes, que solo cambias tú, aunque los agentes pueden proponer algunos para tu `fipni approve`)
- [Secretos](secrets.md): contraseñas y tokens guardados bajo cifrado (`fipni secrets`, `fipni run --secret`; las copias de seguridad nunca contienen la clave que los desbloquea, así que una restauración necesita tu clave de recuperación y `fipni secrets recover`); los permisos de la clave de cada agente, nunca más que los de quien lo invitó; el escáner que rechaza secretos en las páginas; `fipni redact` para tachar uno del historial de una página
- [El ayudante de IA](ai.md): opcional, desactivado mientras no lo actives; encuentra páginas por su significado, y dice qué texto de las páginas envía y adónde

### Referencia y problemas

- [La comprobación de limpieza](tidy.md): páginas huérfanas, casi copias, tareas paradas, fuentes antiguas, citas que no están, datos escritos dos veces y líneas en muchas páginas, en la página de estado, con `fipni tidy` y para los agentes; solo informa; `fipni tidy dismiss` oculta un aviso que está bien
- [API REST](api.md), y [una guía corta para agentes](rest-guide.md) que también sirve como skill
- [Glosario](glossary.md): qué significa cada palabra en Fipni
- [Qué hacer cuando `fipni check` encuentra un problema](problems.md)
- [Historial de cambios](../../CHANGELOG.md) (en inglés)
- [Hoja de ruta](../../ROADMAP.md) (en inglés)

## Ajustes

Archivo opcional `config.json` en la carpeta de datos. El asistente de configuración rellena casi todo ([setup.md](setup.md)); `fipni setup show` muestra todos los ajustes, y los [Ajustes](web.md#ajustes) de la página web cambian casi todos. Estos son los valores por defecto:

```json
{"listen": "127.0.0.1:8765", "network_listen": "", "network_names": [], "depth_warning": 10,
 "backup_every": "24h", "backup_keep": 14, "backup_dir": "", "source_max_age_days": 180,
 "todo_stale_days": 30,
 "approval_for": "others_pages", "agents_may_stop": true, "brake_window": "10m", "brake_changes": 60,
 "ai_url": "", "ai_model": "", "trusted_proxies": []}
```

`listen` no está cifrado, así que debe ser `127.0.0.1` o `[::1]`. Para otros ordenadores, usa `network_listen` ([guía](network.md)): una dirección privada, o `0.0.0.0:8766` para [cualquier IP](network.md#cualquier-ip).
`trusted_proxies` tiene la dirección de un proxy inverso delante de Fipni ([guía](reverse-proxy.md)). Solo una persona lo pone.
`source_max_age_days` es cuándo una fuente de una página se considera antigua en la [página de estado](web.md): ese número de días después del día en que se comprobó por última vez.
`todo_stale_days` es cuándo una tarea sin terminar (abierta, o tomada por un agente) se considera parada en la [comprobación de limpieza](tidy.md): ese número de días después de su último cambio.

**Ajustes de seguridad.** Solo una persona los cambia, en la página de Ajustes (que pide la contraseña web) o editando este archivo; los agentes no pueden. Fipni lee el archivo al arrancar, y no arranca si un ajuste está mal escrito. Solo protegen algo cuando los agentes no pueden actuar como el usuario de Fipni: consulta [own-user.md](own-user.md).

| Ajuste | Por defecto | Qué hace |
|---|---|---|
| `approval_for` | `"others_pages"` | Qué cambios de los agentes esperan tu aprobación: los cambios en páginas de las que es dueño otro agente, salvo las ediciones en carpetas que hayas [compartido](safety.md#compartir-una-carpeta-entre-agentes) con él; `"all_changes"`; o `"nothing"` (no recomendado) |
| `agents_may_stop` | `true` | Un agente puede activar el interruptor de emergencia. Solo tú puedes desactivarlo |
| `brake_window`, `brake_changes` | `"10m"`, `60` | Un agente puede hacer como mucho 60 cambios en 10 minutos; el siguiente pone en pausa a ese agente hasta que ejecutes `fipni resume --agent NOMBRE` o pulses **Reanudar** en la página de estado. Como cambios solo cuentan los que llegaron a hacerse. Las peticiones rechazadas tienen su propia cuenta, con los mismos números: la número 60 en 10 minutos también pone en pausa al agente. `"off"` desactiva las dos cuentas |

**El ayudante de IA** ([ai.md](ai.md)) está desactivado mientras no pongas `ai_url`, y solo tú lo activas, de las mismas dos formas. Cuando está activado, el texto de las páginas y las palabras de las búsquedas van al servidor del modelo en `ai_url`, como `"http://127.0.0.1:1234"` para LM Studio en este ordenador (Fipni añade la ruta); `ai_model` es el nombre del modelo de embeddings tal como ese servidor lo muestra. Si vacías `ai_url`, se desactiva. `fipni serve` dice al arrancar si está activado y adónde envía. Lee [ai.md](ai.md) antes de activarlo: dice qué se envía, y qué cambia si la dirección no es este ordenador.

## Desarrollo y pruebas

¿Quieres ayudar? Lee primero [CONTRIBUTING.md](../../CONTRIBUTING.md) (en inglés).

```bash
./scripts/check.sh
```

Comprueba el formato, ejecuta `go vet` y `staticcheck` (más errores comunes, y código que no hace nada), ejecuta todas las pruebas, vuelve a ejecutarlas con el detector de carreras de Go (detiene una prueba cuando dos partes del programa usan los mismos datos a la vez sin turnarse; en Linux necesita un compilador de C, como gcc), compila Fipni sin código C para cada sistema y, por último, ejecuta `govulncheck`: falla cuando el código de Fipni llama a una función de Go o de una biblioteca con un fallo de seguridad conocido.

**Necesita internet cada vez que se ejecuta, no solo la primera:** Go descarga `staticcheck` y `govulncheck` por versión y pregunta por ellos a su servidor de módulos cada vez, aunque ya los tenga, y `govulncheck` lee la base de datos de vulnerabilidades de Go. Sus versiones están al principio de `check.sh`; no hace falta instalar nada.

El mismo `check.sh` se ejecuta también en los ordenadores de GitHub (GitHub Actions; los archivos están en `.github/workflows/`), en Linux con cada envío (push) a `main` que cambia más que los archivos Markdown de la raíz, las guías y las imágenes de `docs/images`, y cuando se inicia a mano desde la pestaña Actions ("Run workflow"). En un Mac se ejecuta una vez por semana, a mano, y para la etiqueta de una versión. En Windows, con cada uno de esos envíos, solo se ejecutan `go vet`, las pruebas y la prueba del servicio de más abajo.

`./scripts/docker-test.sh docker` (o `podman`) construye la [imagen para contenedores](docker.md) y la usa de verdad. No es parte de `check.sh`, porque necesita Docker o Podman; GitHub lo ejecuta en los mismos momentos que las comprobaciones de Linux.

`./scripts/service-test.sh` instala, actualiza y desinstala `fipni service` de verdad. Es **solo para un ordenador que se tira después**, y solo empieza si `FIPNI_THROWAWAY=yes` está definido y allí no hay todavía nada de Fipni; GitHub lo ejecuta en Linux en los mismos momentos que las comprobaciones de Linux, `service-test-windows.ps1` en Windows con cada uno de esos envíos, y `service-test-mac.sh` en un Mac cuando se ejecutan las comprobaciones del Mac.

`./scripts/release.sh v0.0.0-trial CARPETA` construye los archivos de una versión a partir del último commit, y no publica nada. GitHub también lo hace en cada uno de esos envíos, y los instala con los scripts de verdad en Linux, un Mac y Windows, hasta una primera página guardada (`install-test.sh` e `install-test.ps1`, también **solo para un ordenador que se tira después**). Solo cuando se envía la etiqueta de una versión, y han pasado todas las comprobaciones, se publican ([release.yml](https://github.com/fipni-app/fipni/blob/main/.github/workflows/release.yml)).

<details>
<summary>Más pruebas y comandos para quien contribuye</summary>

El escáner de escritura y `fipni redact` (tachar) también tienen pruebas de fuzzing: Go se inventa entradas y comprueba lo que siempre debe cumplirse, como "después de tachar, el escáner no encuentra nada". `check.sh` ejecuta solo sus entradas de partida; una ejecución más larga se hace a mano, de una en una (una entrada que falla se guarda en `internal/core/testdata/fuzz/`):

```bash
go test -run '^$' -fuzz '^FuzzScrub$' -fuzztime 10m ./internal/core/
go test -run '^$' -fuzz '^FuzzFindSecrets$' -fuzztime 10m ./internal/core/
```

Las pruebas del programa entero, en `test/`, compilan Fipni, lo arrancan y le hablan. Pueden ejecutarse con el ayudante de IA opcional de tres formas, que elige `FIPNI_TEST_AI`: `off` (la de por defecto, la que ejecuta `check.sh`), `fake` (activado, con un servidor de modelo falso dentro de las pruebas) y `unreachable` (activado, en una dirección donde nada responde, como cuando el servidor del modelo está cerrado). Tienen que pasar igual en las tres: así sabemos que activar o desactivar el ayudante no cambia nada más.

```bash
FIPNI_TEST_AI=fake go test -count=1 ./test/
FIPNI_TEST_AI=unreachable go test -count=1 ./test/
```

Las pruebas con un servidor de modelo de verdad se saltan si no nombras uno, con `FIPNI_REAL_AI_URL=http://127.0.0.1:1234` y `FIPNI_REAL_AI_MODEL=MODELO` delante de `go test -count=1 -run 'TestRealServer|TestRealModelSearch' ./internal/ai/ ./test/`. Solo envían textos inventados.

Después de añadir o actualizar una biblioteca, ejecuta `./scripts/notices.sh` y lee los cambios en `NOTICES`.

</details>

## Nota de seguridad

Las aprobaciones usan el comando `fipni approve`. **Para que eso, y los secretos, protejan de verdad, Fipni debe funcionar con su propio usuario** ([own-user.md](own-user.md)). Un agente que tenga el acceso de ese usuario, o permisos de administrador en la máquina, podría aprobarse a sí mismo y leer todos los secretos.

¿Has encontrado un fallo de seguridad? Por favor, no abras una incidencia pública: [SECURITY.md](../../SECURITY.md) (en inglés) explica cómo avisar en privado.

Fipni está hecho con **Claude Code**, **Grok Bot** y **Grok Build**, con revisiones externas del código por **Codex** y **Google Antigravity**, guiado y probado en el uso diario por quien lo mantiene. Las pruebas automáticas y las comprobaciones de seguridad del repositorio (`./scripts/check.sh`) respaldan ese trabajo.

## Licencia

La Licencia Pública General Affero de GNU, versión 3 o (a tu elección) cualquier versión posterior (AGPL-3.0-or-later). Consulta [LICENSE](../../LICENSE) (el texto oficial, en inglés), y [NOTICES](../../NOTICES) para el código de otros que contiene un Fipni compilado.

En resumen: puedes usar, estudiar, cambiar y compartir Fipni. Si le das una copia a alguien, cambiada o no, o dejas que otras personas usen una copia cambiada a través de la red, tienen que poder conseguir su código fuente con la misma licencia. Este resumen no es asesoramiento legal; lo que cuenta es LICENSE.
