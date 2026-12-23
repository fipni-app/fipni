# Configurar Fipni charlando

El asistente de configuración hace las preguntas que necesita una instalación nueva, como
cada cuánto hacer una copia de seguridad, y escribe las respuestas en `config.json`, el
archivo de ajustes de la carpeta de datos. Está hecho para que **lo ejecute un agente de IA en
un chat**: el agente ejecuta los comandos y te hace las preguntas de una en una, en inglés o
en español. También puedes ejecutarlo tú.

El asistente es un comando del ordenador donde funciona Fipni, `fipni setup`. No es una página
ni una dirección a la que un agente llegue por la red, así que el agente no necesita una
clave para usarlo.

## Qué pregunta, y qué no toca nunca

Pregunta por nueve cosas: el idioma, cada cuánto hacer una copia de seguridad, cuántas
conservar, dónde guardarlas, si otros ordenadores pueden conectarse y con qué nombres llaman a
este, el aviso de profundidad de carpetas, cuándo una fuente de una página se considera
antigua, y cuándo una tarea se considera parada.

**Nunca cambia los ajustes de seguridad** (`approval_for`, `agents_may_stop`, `brake_window`,
`brake_changes`): el asistente lo ejecuta un agente, y un agente no debe ser quien afloje sus
propios cerrojos. Esos los cambias tú, en los [Ajustes](web.md#ajustes) de la página web o editando
`config.json` ([safety.md](safety.md)). Lo
mismo vale para invitar agentes (`fipni invite`), los paquetes de reglas (`fipni rules`) y
configurar los secretos (`fipni secrets init`). Tampoco cambia nunca `listen`, la dirección
para este ordenador. Ni activa nunca el ayudante de IA (`ai_url`, `ai_model`): eso envía el
texto de las páginas a un modelo, y esa decisión solo la tomas tú, en esos mismos dos sitios
([ai.md](ai.md)).
Ni `trusted_proxies`, los proxies inversos a los que Fipni cree sobre la dirección de un
navegador: una entrada equivocada dejaría a un navegador saltarse el bloqueo de entrada de la
página web, y dejaría usar MCP con otro nombre ([reverse-proxy.md](reverse-proxy.md)).

## Los comandos

Pon `--data CARPETA` antes de la palabra si la carpeta de datos no es `.fipni` en tu carpeta
personal.

| Comando | Qué hace |
|---|---|
| `fipni setup questions` | Las preguntas, cada una con su valor actual, para qué sirve, qué se recomienda y la opción con la que se responde. No cambia nada |
| `fipni setup apply --OPCIÓN VALOR ...` | Guarda las respuestas dadas. Todos los demás ajustes de `config.json` quedan como estaban |
| `fipni setup show` | Todos los ajustes con su valor actual: los del asistente y los tuyos |

Las opciones de `apply`, una por pregunta:

| Opción | Ejemplo | Ajuste |
|---|---|---|
| `--backup-every` | `24h`, `6h`, `168h` (una semana), `off` | `backup_every` |
| `--backup-keep` | `14` | `backup_keep` |
| `--backup-dir` | `/media/usb/fipni-backups`, o `default` | `backup_dir` |
| `--network-listen` | `192.168.1.20:8766`, `0.0.0.0:8766` para [cualquier IP](network.md#cualquier-ip), o `off` | `network_listen` |
| `--network-names` | `mypc.example,mypc`, o `none`; en [un contenedor](docker.md), también `192.168.1.20` | `network_names` |
| `--depth-warning` | `10` | `depth_warning` |
| `--source-max-age-days` | `180` | `source_max_age_days` |
| `--todo-stale-days` | `30` | `todo_stale_days` |

El idioma no está en `config.json`: lo elige `FIPNI_LANG=es` o `FIPNI_LANG=en`, para el
asistente como para cualquier comando. Si Fipni funciona como servicio, está en su archivo de
servicio ([own-user.md](own-user.md#2-ajustes)).

## Cómo es una buena charla de configuración

1. El agente ejecuta `fipni setup questions` (con `FIPNI_LANG=es` para español) y lo lee.
2. Te hace cada pregunta con palabras sencillas, de una en una: para qué sirve, el valor
   actual, qué se recomienda. Tú respondes con tus palabras.
3. Ejecuta `fipni setup apply` con una opción por cada respuesta distinta de la actual, y te
   enseña toda la salida: cada ajuste como antes -> después, y luego tus siguientes pasos, con una
   última línea sobre cómo darlos con el usuario propio de Fipni ([own-user.md](own-user.md)). En una
   instalación nueva en la que mantienes todos los valores por defecto, da igualmente una respuesta
   tal como está, como `--backup-every 24h`, para que recibas los pasos siguientes.
4. Los siguientes pasos los das tú: iniciar Fipni (o reiniciarlo, porque Fipni lee sus ajustes
   al arrancar), invitar a cada agente con `fipni invite NOMBRE` y, si quieres secretos,
   ejecutar `fipni secrets init` una vez. `fipni setup show` muestra los ajustes de seguridad, que
   cambias tú a mano.

`apply` comprueba las respuestas como las comprueba Fipni al arrancar, antes de escribir nada.
Una respuesta con la que Fipni no arrancaría, como una carpeta de copias dentro de la carpeta
de datos, se rechaza y no se escribe nada. Una opción de seguridad se rechaza igual. Si
`config.json` ya tiene un error, lo corriges tú a mano primero: el asistente no adivina qué se
quería decir. El archivo se sustituye de una vez, así que un corte a medias deja los ajustes
anteriores enteros.

Si todas las respuestas son ya el valor actual, `apply` no escribe nada. Si aún no hay
`config.json`, dice que son los valores por defecto de Fipni, que usa sin archivo, y da igualmente
los pasos siguientes.

Para otros ordenadores, la pregunta muestra las direcciones privadas de este ordenador, cada una lista
para responder y con la conexión de red en la que está, como `tailscale0`. Si la dirección que eliges no es
ahora una de las direcciones de este ordenador, `apply` la guarda y te avisa: Fipni no arrancará hasta que
la dirección exista (por ejemplo, hasta que Tailscale esté encendido). Con cualquier IP, `apply` dice qué
abre eso y qué cubrirá el certificado.

## En una instalación que funciona con su propio usuario

Ahí ([own-user.md](own-user.md)), la carpeta de datos pertenece al usuario `fipni`, y el
agente no puede leerla ni escribir en ella. Es a propósito. El asistente lo dice y da el
comando que hay que usar. Entonces ejecutas tú los dos comandos
([en un Mac](own-user.md#en-un-mac), [en Windows](own-user.md#en-windows)), y el agente lleva la charla:

```bash
sudo -u fipni /usr/local/bin/fipni setup questions
```

Pega la salida en el chat. El agente te hace las preguntas y escribe la línea de `apply` para
que la ejecutes, por ejemplo:

```bash
sudo -u fipni /usr/local/bin/fipni setup apply --backup-every 12h --backup-dir /media/usb/fipni-backups
```

Si ha funcionado: `Saved in /var/lib/fipni/.fipni/config.json`, con cada cambio en una lista.
Después, `sudo /usr/local/bin/fipni service restart`. Una carpeta de copias en otra
unidad también debe figurar en el archivo del servicio, o fallan todas las copias: consulta
[backups.md](backups.md#otra-unidad-con-fipni-como-servicio).

**En español con `sudo`:** `sudo` no deja pasar `FIPNI_LANG`. O tu sistema está en español
(`sudo` sí deja pasar `LANG`), o pon `env FIPNI_LANG=es` delante del programa:
`sudo -u fipni env FIPNI_LANG=es /usr/local/bin/fipni setup questions`. Entonces la respuesta
empieza por `Guardado en`.

## Mover una instalación antigua

`fipni restore` necesita una carpeta vacía, y el `config.json` del asistente haría que no lo
estuviera. Así que **restaura primero** ([backups.md](backups.md)): la copia trae sus propios
ajustes. Después ejecuta el asistente para cambiar los que quieras.
