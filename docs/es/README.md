# Fipni

Un "segundo cerebro", wiki y guía para agentes de IA, alojado en tu propio ordenador: un agente
lo lee antes de trabajar y escribe en él lo que aprende.

**Versión preliminar.** Fipni es joven y todavía cambia a menudo. Aún no hay instaladores ni
programas listos para usar: se compila desde su código fuente, lo que lleva un minuto.

Fipni guarda páginas con historial, papelera, etiquetas, búsqueda y un
índice automático, y hace copias de seguridad. Los agentes lo usan por MCP o por una API REST,
cada uno con su propia clave, desde este ordenador o, con cifrado, desde otros. Cambiar la
página de otro agente espera la aprobación de una persona, hay un interruptor de emergencia, y
los secretos se guardan aparte, cifrados. Los agentes pueden pasarse trabajo en una lista de
tareas compartida, y cada chat empieza con un resumen del trabajo actual, sus reglas, su bandeja de entrada y lo
que ha cambiado. Las páginas se pueden mover sin romper los enlaces que llevan a ellas, decir de
dónde salen sus datos y seguir plantillas; las decisiones y los errores quedan anotados y se
muestran a cada agente al empezar. Una comprobación de limpieza lista las páginas huérfanas,
las casi copias, las tareas paradas, las fuentes antiguas, las citas que no están, los datos escritos dos veces y las
líneas en muchas páginas, y no cambia nada.

Las palabras que usa Fipni en español: [glosario](glosario.md).

## Compilar y ejecutar

Sus pruebas pasan en Linux y en macOS (Apple silicon). También se compila para Windows, pero
todavía no se ha ejecutado allí. Los comandos de abajo son para la shell bash.

Necesita `git` y Go 1.26 o más reciente. Descarga la versión más nueva de <https://go.dev/dl/>: el Go que
empaqueta una distribución de Linux suele ser más antiguo. Un Go más antiguo puede compilar Fipni
sin decir nada: descarga Go 1.26.0, el más antiguo que sirve, y compila con ese, sin los arreglos
de seguridad hechos desde entonces. Después de compilar, `go version fipni` muestra el Go que se
usó de verdad.

Descarga el código, compila Fipni y arráncalo:

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
./fipni serve --data ./data
```

Guarda todo lo que sabe en la carpeta `data` de ahí.

En una segunda terminal, desde la misma carpeta, crea una clave para ti y guarda una página.
Pega el código del primer comando cuando el segundo te lo pida:

```bash
./fipni invite --data ./data me
./fipni join --url http://127.0.0.1:8765 --save ./data/me.key
curl -H @<(printf 'Authorization: Bearer %s' "$(cat data/me.key)") \
  -d '{"path":"notas/primera","title":"Primera nota","content":"Hola"}' \
  http://127.0.0.1:8765/api/v1/pages
```

Esa última forma (en la shell bash) mantiene la clave fuera de la línea de comandos y de la
pantalla. La respuesta muestra la página guardada con `"revision":1`. Pulsa Ctrl+C en la
primera terminal para detenerlo.

Para que Fipni hable en español, define `FIPNI_LANG=es` (por ejemplo, `FIPNI_LANG=es ./fipni serve
--data ./data`).

- [Configurar charlando](setup.md): el asistente de configuración, `fipni setup`, que un agente
  ejecuta contigo en un chat (copias de seguridad, otros ordenadores y más; nunca los ajustes
  de seguridad)
- [Copias de seguridad, restauración y exportación](backups.md)
- [Conectar un agente (MCP)](connect.md)
- [Agentes en otros ordenadores](network.md)
- [Ejecutar Fipni con su propio usuario](own-user.md): hace falta para que las aprobaciones
  sirvan de algo cuando los agentes pueden ejecutar comandos en el ordenador de Fipni
- [Agentes que trabajan juntos](working-together.md): el resumen al empezar una sesión, los
  traspasos y la lista de tareas compartida (`fipni todos`), y los paquetes de reglas
  (`fipni rules`)
- [Conocimiento fiable](knowledge.md): los enlaces entre páginas y cómo mover una página sin
  romperlos (`fipni links`), las fuentes, las plantillas (`fipni templates`), el registro de
  decisiones y la lista de errores
- [Mantener a los agentes bajo control](safety.md): aprobaciones, las carpetas compartidas
  entre agentes (`fipni share`), el interruptor de emergencia, el freno de cambios, deshacer, y
  los paquetes de reglas (`fipni rules`: consejos por escrito para los agentes, que solo cambias
  tú, aunque los agentes pueden proponer algunos para tu `fipni approve`)
- [Secretos](secrets.md): contraseñas y tokens guardados bajo cifrado (`fipni secrets`,
  `fipni run --secret`; las copias de seguridad nunca contienen la clave que los desbloquea,
  así que una restauración necesita tu clave de recuperación y `fipni secrets recover`); los
  permisos de la clave de cada agente, nunca más que los de quien lo invitó; el escáner que
  rechaza secretos en las páginas; `fipni redact` para tachar uno del historial de una página
- [La comprobación de limpieza](tidy.md): páginas huérfanas, casi copias, tareas paradas,
  fuentes antiguas, citas que no están, datos escritos dos veces y líneas en muchas páginas, en la página de estado, con `fipni tidy` y para
  los agentes; solo informa; `fipni tidy dismiss` oculta un aviso que está bien
- [La página web](web.md): una página de solo lectura para personas; se entra con `fipni web`
- [El ayudante de IA](ai.md): opcional, desactivado mientras no lo actives; encuentra páginas
  por su significado, y dice qué texto de las páginas envía y adónde
- [API REST](api.md), y [una guía corta para agentes](rest-guide.md) que también sirve como skill
- [Glosario](glossary.md): qué significa cada palabra en Fipni
- [Qué hacer cuando `fipni check` encuentra un problema](problems.md)

### Ajustes

Archivo opcional `config.json` en la carpeta de datos. El asistente de configuración rellena
casi todo ([setup.md](setup.md)); `fipni setup show` muestra todos los ajustes. Estos son los
valores por defecto:

```json
{"listen": "127.0.0.1:8765", "network_listen": "", "network_names": [], "depth_warning": 10,
 "backup_every": "24h", "backup_keep": 14, "backup_dir": "", "source_max_age_days": 180,
 "todo_stale_days": 30,
 "approval_for": "others_pages", "agents_may_stop": true, "brake_window": "10m", "brake_changes": 60,
 "ai_url": "", "ai_model": ""}
```

`listen` no está cifrado, así que debe ser `127.0.0.1` o `[::1]`. Para otros ordenadores, usa
`network_listen` ([guía](network.md)).
`source_max_age_days` es cuándo una fuente de una página se considera antigua en la
[página de estado](web.md): ese número de días después del día en que se comprobó por última
vez.
`todo_stale_days` es cuándo una tarea sin terminar (abierta, o tomada por un agente) se
considera parada en la [comprobación de limpieza](tidy.md): ese número de días después de su último cambio.

**Ajustes de seguridad.** Solo una persona los cambia, editando este archivo; los
agentes no pueden. Fipni los lee al arrancar, y no arranca si uno está mal escrito. Solo
protegen algo cuando los agentes no pueden actuar como el usuario de Fipni: consulta
[own-user.md](own-user.md).

| Ajuste | Por defecto | Qué hace |
|---|---|---|
| `approval_for` | `"others_pages"` | Qué cambios de los agentes esperan tu aprobación: los cambios en páginas de las que es dueño otro agente, salvo las ediciones en carpetas que hayas [compartido](safety.md#compartir-una-carpeta-entre-agentes) con él; `"all_changes"`; o `"nothing"` (no recomendado) |
| `agents_may_stop` | `true` | Un agente puede activar el interruptor de emergencia. Solo tú puedes desactivarlo |
| `brake_window`, `brake_changes` | `"10m"`, `60` | Un agente puede hacer como mucho 60 cambios en 10 minutos; el siguiente pone en pausa a ese agente hasta que ejecutes `fipni resume --agent NOMBRE`. Como cambios solo cuentan los que llegaron a hacerse. Las peticiones rechazadas tienen su propia cuenta, con los mismos números: la número 60 en 10 minutos también pone en pausa al agente. `"off"` desactiva las dos cuentas |

**El ayudante de IA** ([ai.md](ai.md)) está desactivado mientras no pongas `ai_url`, y
solo tú lo activas, editando este archivo. Cuando está activado, el texto de las páginas y las
palabras de las búsquedas van al servidor del modelo en `ai_url`, como
`"http://127.0.0.1:1234"` para LM Studio en este ordenador (Fipni añade la ruta); `ai_model` es
el nombre del modelo de embeddings tal como ese servidor lo muestra. Si vacías `ai_url`, se
desactiva. `fipni serve` dice al arrancar si está activado y adónde envía. Lee
[ai.md](ai.md) antes de activarlo: dice qué se envía, y qué cambia si la dirección no es
este ordenador.

## Comprobar el código

¿Quieres ayudar? Lee primero [CONTRIBUTING.md](../../CONTRIBUTING.md) (en inglés).

```bash
./scripts/check.sh
```

Comprueba el formato, ejecuta `go vet` y `staticcheck` (más errores comunes, y código que no hace
nada), ejecuta todas las pruebas, vuelve a ejecutarlas con el detector de carreras de Go (detiene una
prueba cuando dos partes del programa usan los mismos datos a la vez sin turnarse; en Linux necesita
un compilador de C, como gcc), compila Fipni sin código C para cada sistema y, por último, ejecuta
`govulncheck`: falla cuando el código de Fipni llama a una función de Go o de una biblioteca con un
fallo de seguridad conocido.

**Necesita internet cada vez que se ejecuta, no solo la primera:** Go descarga `staticcheck` y
`govulncheck` por versión y pregunta por ellos a su servidor de módulos cada vez, aunque ya los tenga, y
`govulncheck` lee la base de datos de vulnerabilidades de Go. Sus versiones están al principio de
`check.sh`; no hace falta instalar nada.

El mismo `check.sh` se ejecuta también en los ordenadores de GitHub (GitHub Actions; los archivos
están en `.github/workflows/`): en Linux con cada envío (push) a `main`, y en un Mac solo cuando se
inicia a mano desde la pestaña Actions ("Run workflow").

El escáner de escritura y `fipni redact` (tachar) también tienen pruebas de fuzzing: Go se inventa entradas y
comprueba lo que siempre debe cumplirse, como "después de tachar, el escáner no encuentra nada". `check.sh`
ejecuta solo sus entradas de partida; una ejecución más larga se hace a mano, de una en una (una entrada que
falla se guarda en `internal/core/testdata/fuzz/`):

```bash
go test -run '^$' -fuzz '^FuzzScrub$' -fuzztime 10m ./internal/core/
go test -run '^$' -fuzz '^FuzzFindSecrets$' -fuzztime 10m ./internal/core/
```

Las pruebas del programa entero, en `test/`, compilan Fipni, lo arrancan y le hablan. Pueden
ejecutarse con el ayudante de IA opcional de tres formas, que elige `FIPNI_TEST_AI`: `off` (la
de por defecto, la que ejecuta `check.sh`), `fake` (activado, con un servidor de modelo falso
dentro de las pruebas) y `unreachable` (activado, en una dirección donde nada responde, como
cuando el servidor del modelo está cerrado). Tienen que pasar igual en las tres: así sabemos
que activar o desactivar el ayudante no cambia nada más.

```bash
FIPNI_TEST_AI=fake go test -count=1 ./test/
FIPNI_TEST_AI=unreachable go test -count=1 ./test/
```

Las pruebas con un servidor de modelo de verdad se saltan si no nombras uno, con
`FIPNI_REAL_AI_URL=http://127.0.0.1:1234` y `FIPNI_REAL_AI_MODEL=MODELO` delante de
`go test -count=1 -run 'TestRealServer|TestRealModelSearch' ./internal/ai/ ./test/`. Solo
envían textos inventados.

Después de añadir o actualizar una biblioteca, ejecuta `./scripts/notices.sh` y lee los
cambios en `NOTICES`.

## Nota de seguridad

Las aprobaciones usan el comando `fipni approve`. **Para que eso, y los secretos, protejan de
verdad, Fipni debe funcionar con su propio usuario** ([own-user.md](own-user.md)). Un agente
que tenga el acceso de ese usuario, o permisos de administrador en la máquina, podría
aprobarse a sí mismo y leer todos los secretos.

¿Has encontrado un fallo de seguridad? Por favor, no abras una incidencia pública:
[SECURITY.md](../../SECURITY.md) (en inglés) explica cómo avisar en privado.

## Licencia

La Licencia Pública General Affero de GNU, versión 3 o (a tu elección) cualquier versión
posterior (AGPL-3.0-or-later). Consulta [LICENSE](../../LICENSE) (el texto oficial, en inglés),
y [NOTICES](../../NOTICES) para el código de otros que contiene un Fipni compilado.

En resumen: puedes usar, estudiar, cambiar y compartir Fipni. Si le das una copia a alguien,
cambiada o no, o dejas que otras personas usen una copia cambiada a través de la red, tienen
que poder conseguir su código fuente con la misma licencia. Este resumen no es asesoramiento
legal; lo que cuenta es LICENSE.
