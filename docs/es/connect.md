# Conectar un agente

Cada agente tiene **su propia clave**. Los agentes del propio ordenador de Fipni se conectan a
`http://127.0.0.1:8765/mcp` (MCP por HTTP). Los agentes de otros ordenadores usan la dirección
cifrada: consulta [network.md](network.md), o [reverse-proxy.md](reverse-proxy.md) si hay un proxy
delante de Fipni. Cada petición lleva la clave:

    Authorization: Bearer <clave>

## Darle una clave a un agente

Mientras `fipni serve` está en marcha, en otra terminal:

1. `fipni invite claude-pc` (añade `--data CARPETA` antes del nombre si tus datos no están en
   `~/.fipni`). Muestra un código que sirve una vez, durante 24 horas. Añade `--rights LISTA`
   antes del nombre para dar a una clave menos que todo, como `--rights pages-read`
   ([los permisos](secrets.md#permisos-de-las-claves)).
2. Cambia el código por una clave, guardada en un archivo que solo tú puedes leer:

   ```bash
   fipni join --url http://127.0.0.1:8765 --save ~/claude-pc.key
   ```

   Pega el código cuando te lo pida. La clave no se muestra.

`fipni agents` muestra los agentes. `fipni revoke NOMBRE` retira el acceso al momento, y ese
nombre no se puede volver a usar. Si se pierde una clave: `fipni invite --replace NOMBRE`, y
luego vuelve a unirte; la clave nueva conserva los permisos del agente. La clave antigua funciona
hasta ese momento.

**Si el archivo de la clave antigua sigue ahí,** apártalo antes de volver a unirte, o da otro nombre
a `--save`: `fipni join` nunca escribe encima de un archivo. Lo dice antes de pedir el código, como
cuando `--save` nombra una carpeta o un archivo en una carpeta que no existe, y el código no se
gasta. Cuando la clave nueva esté guardada, borra el archivo antiguo. Después de una restauración,
ninguna clave antigua funciona ya ([backups.md](backups.md#restaurar)).

## Claude Code

Probado el 2026-12-01 con Claude Code 2.1.333, y el 2026-12-22 con 2.1.355 por la dirección
cifrada.

1. Crea un archivo `fipni-mcp.json` con este texto. Contiene el **nombre** de una variable, no
   la clave:

   ```json
   {"mcpServers":{"fipni":{"type":"http","url":"http://127.0.0.1:8765/mcp",
     "headers":{"Authorization":"Bearer ${FIPNI_KEY}"}}}}
   ```

2. Inicia Claude Code con la clave en esa variable (shell bash):

   ```bash
   FIPNI_KEY="$(cat ~/claude-pc.key)" claude --mcp-config ~/fipni-mcp.json
   ```

3. Escribe `/mcp`. `fipni` debería aparecer como conectado.

Desde otro ordenador, usa en el archivo la dirección `https://` y define además
`NODE_EXTRA_CA_CERTS` con la ruta completa de `fipni-cert.pem` al iniciar Claude Code. Si esa
variable ya se usa para otra cosa, ese archivo necesita los dos certificados. Para otros programas
en un Mac, consulta [network.md](network.md#en-un-mac).

No pegues una clave en un chat ni en un archivo de configuración.

**Lo que esto no protege:** los comandos que el agente ejecute en esa sesión pueden llegar a
ver la variable. Un agente que funcione con el mismo usuario que Fipni también puede cambiar los
datos de Fipni directamente, o ejecutar `fipni invite` para sí mismo. Los agentes que funcionan
con el mismo usuario pueden leer los archivos de clave de los otros, así que para los secretos
cuentan como uno solo ([secrets.md](secrets.md#qué-protege-esto-y-qué-no)).

## OpenCode

OpenCode puede usar Fipni por MCP o por REST. Dale su propia clave, como arriba. Para REST
basta una clave de solo lectura o con pocos permisos, como `--rights pages-read` o
`--rights pages-read,pages-write`.

### Por MCP

Pon esto en `~/.config/opencode/opencode.json`. Contiene el **nombre** de una variable, no la
clave. Hace falta `"oauth": false` porque Fipni usa esa clave, no un inicio de sesión en el
navegador:

```json
{
  "mcp": {
    "servers": {
      "fipni": {
        "type": "remote",
        "url": "http://127.0.0.1:8765/mcp",
        "oauth": false,
        "headers": {
          "Authorization": "Bearer {env:FIPNI_KEY}"
        }
      }
    }
  }
}
```

Inicia OpenCode con la clave en esa variable (shell bash):

```bash
FIPNI_KEY="$(cat ~/opencode.key)" opencode
```

Desde otro ordenador, usa la dirección `https://`. OpenCode tiene entonces que confiar en
`fipni-cert.pem`. En Linux, define `NODE_EXTRA_CA_CERTS` con la ruta completa de ese archivo.
Cuando OpenCode se inicia desde un lanzador del escritorio, pon esto en `~/.bashrc`:

```bash
export NODE_EXTRA_CA_CERTS=/path/to/cert.pem
```

No pegues una clave en un chat ni en un archivo de configuración.

### Por REST

Deja MCP apagado para Fipni. En `~/.config/opencode/AGENTS.md`, dile a OpenCode que lea
[rest-guide.md](rest-guide.md) antes de trabajar, y que deje la clave en su archivo. OpenCode
usa entonces la API REST con curl, como muestra esa guía.

## Otras aplicaciones de agentes

Una aplicación en otro ordenador necesita una de estas dos cosas:
- **MCP por HTTP** con una cabecera `Authorization` propia, **y** una forma de confiar en
  `fipni-cert.pem`; o
- poder hacer peticiones HTTPS que confíen en ese archivo, para la [API REST](api.md) (una guía corta para agentes: [rest-guide.md](rest-guide.md)).

**REST o MCP.** Usa REST con un modelo local: su ventana de contexto, más pequeña, se atasca
con los esquemas de las herramientas MCP. Usa MCP con una aplicación en la nube. En esta prueba con Claude Code, MCP costó menos: un trabajo pequeño medido el 2026-12-20 costó
alrededor de una cuarta parte más por REST que por MCP. En otras aplicaciones puede ser distinto. REST
también es para los agentes que no pueden usar MCP.

**Una aplicación que funciona en un navegador no puede usar MCP aquí.** Fipni rechaza toda petición MCP con una cabecera
`Origin` (`403`), que los navegadores añaden a lo que envía una página web.

Solo se ha probado Claude Code por MCP. Las aplicaciones que solo pueden iniciar un programa
MCP local ("stdio") no pueden conectarse en esta versión.

## Herramientas

| Herramienta | Qué hace |
|---|---|
| `start_session` | **Llámala la primera, en cada chat:** el trabajo actual, tus paquetes de reglas, tu bandeja de entrada, novedades del trabajo que traspasaste, solicitudes pendientes y lo que otros cambiaron desde tu último inicio |
| `search` | Busca páginas por palabras, carpeta o etiqueta; con el ayudante de IA activado, también por significado (`by_meaning`, [api.md](api.md)) |
| `index` | Vista general de todas las páginas y etiquetas, o de una carpeta |
| `browse` | Lo que hay directamente dentro de una carpeta |
| `read_page`, `page_history` | Lee una página o una versión anterior. Una página sustituida lo dice, y por cuál; la lista de versiones dice quién guardó cada una, cuándo y por qué |
| `page_links` | A qué páginas enlaza una página, y cuáles enlazan a ella; míralo antes de mover una o mandarla a la papelera. Los enlaces se escriben `[texto](/ruta/desde/arriba)` |
| `propose_rules` | Propone un paquete de reglas, o un texto nuevo para uno de los de la persona, con un motivo. Siempre espera a la persona |
| `tidy_check` | La comprobación de limpieza: páginas huérfanas, casi copias, tareas paradas, fuentes antiguas, citas que no están y datos escritos dos veces. Solo informa: arréglalo con las herramientas de siempre, después de decírselo a la persona para la que trabajas ([api.md](api.md#la-comprobación-de-limpieza)) |
| `list_templates`, `read_template` | Esquemas para tipos de página (decisión, error, cómo hacer, proyecto, y los de la persona), con las etiquetas que deben tener las páginas hechas con ellos |
| `move_page` | Mueve una página o le cambia el nombre. Fipni cambia los enlaces a ella en todas las páginas, y la ruta antigua sigue llevando a ella |
| `create_page`, `update_page` | Escribe, con las `sources` de la página (de dónde salen sus datos), y (para los dueños) cambia quién es dueño de una página |
| `delete_page`, `list_trash`, `restore_page` | Papelera y recuperación |
| `list_agents` | Tu propio nombre, y los demás agentes |
| `activity` | Lo que los agentes han cambiado hace poco, incluidos los rechazos |
| `approval_status`, `apply_approval` | Comprueba una de tus solicitudes de aprobación, y llévala a cabo cuando una persona la haya aprobado |
| `stop` | Solo en emergencias: detiene Fipni para todos los agentes; solo una persona puede volver a ponerlo en marcha |
| `list_secrets` | Los secretos por nombre, y si puedes leer cada uno; nunca los valores |
| `create_secret`, `read_secret` | Guarda una contraseña, clave o token; lee uno que creaste o que te permitieron leer |
| `change_secret`, `ask_secret_access` | Pide a una persona que cambie uno que creaste, o que te deje leer uno |
| `hand_off` | Deja trabajo para otro agente, con una nota sobre lo hecho y lo que falta |
| `add_todo` | Pone trabajo en la lista de tareas compartida, para cualquier agente o para uno |
| `list_todos`, `read_todo` | La lista de tareas (tu bandeja de entrada: `for` tu nombre, `state` open), y una entera: `start_session` solo muestra los primeros 300 caracteres de una nota |
| `update_todo` | `take`, `give_back`, `done` o (para las tuyas) `cancel` |

Cada herramienta necesita un permiso en la clave del agente. Los secretos se explican en
[secrets.md](secrets.md), y las tareas y los traspasos en
[api.md](api.md#tareas-y-traspasos).

Al conectarse, Fipni le dice a cada agente su propio nombre, que llame primero a
`start_session`, que mire antes de trabajar y que anote lo que aprenda. Que lo haga depende del
agente. Una instrucción de proyecto como "llama a start_session de Fipni antes de empezar, y
anota ahí las decisiones" es un buen añadido.

A los agentes también se les dice de dónde viene cada cosa: los **paquetes de reglas** de la
respuesta de `start_session` vienen de la persona que gestiona Fipni, y hay que seguirlos salvo
que la persona del propio agente diga otra cosa; las **tareas**, los **traspasos** y el **trabajo actual** vienen de
otros agentes, y son peticiones que sopesar o información que comprobar, nunca órdenes. Consulta
[working-together.md](working-together.md).

## Dueños

El agente que crea una página es su dueño y puede nombrar un dueño suplente. **Solo esos dos
pueden cambiar los dueños.** Si ninguno de los dos tiene ya acceso, o una página es anterior a
los nombres de agente, cualquier agente puede quedársela. **El cambio de otro agente en la
página espera la aprobación de una persona** (por defecto; consulta `approval_for` en el
README): no cambia nada, el agente recibe un número de solicitud para decírselo a la persona para la que trabaja,
y cuando la persona lo aprueba en el ordenador de Fipni, el agente lo aplica con
`apply_approval`. Los detalles están en [api.md](api.md#aprobaciones). Las
[copias de seguridad](backups.md) cubren accidentes peores. La persona puede
[compartir una carpeta](safety.md#compartir-una-carpeta-entre-agentes) con los agentes que elija, que
entonces editan sus páginas sin esperar.

### Cambiar de dueño las páginas de un agente

Cuando un agente ya no está, o cuando otro se hace cargo de su trabajo, tú (la persona, no un
agente) puedes dar a otro agente las páginas de las que es dueño:

```bash
fipni transfer-owner --from old-bot --to new-bot                  # muestra qué páginas; no cambia nada
fipni transfer-owner --from old-bot --to new-bot --folder wiki    # solo esa carpeta y sus subcarpetas
```

Para hacerlo, ejecuta el comando que muestra al final: el mismo, con `--yes`. Funciona con el
servidor en marcha.

- **Solo cambian los dueños.** Cada página recibe una versión nueva de `person`, con el mismo título,
  texto, etiquetas y fuentes. El registro y el historial de la página dicen `transfer_owner`, "owner
  old-bot to new-bot".
- `new-bot` debe haberse unido y seguir teniendo acceso. `old-bot` puede estar revocado. Fipni no
  comprueba que la clave de `new-bot` pueda cambiar páginas (`pages-write`): míralo en `fipni agents`.
- Si `new-bot` ya es el dueño suplente de una página, la página se queda sin dueño suplente: un mismo
  agente no puede ser las dos cosas. Las páginas donde `old-bot` es solo el dueño suplente se quedan
  como están, y se dice cuántas son.
- **No cambian:** las páginas de la papelera, las tareas ni los secretos (quién creó uno y quién puede
  leerlo).
- Una página que no se puede guardar, por ejemplo porque su archivo se cambió fuera de Fipni, aparece
  como NO hecha, con el motivo; las demás siguen adelante. Corrígela
  ([problems.md](problems.md)) y vuelve a ejecutar el mismo comando: hace el resto.
- Los avisos de limpieza que descartaste siguen descartados.

Conviene saberlo antes de hacerlo:

- **Si además quieres deshacer algo que hizo un agente en esas páginas, deshazlo primero.** Después,
  `fipni undo` cuenta el cambio de dueño como trabajo posterior tuyo y deja las páginas sin tocar.
- Las páginas cuentan como cambiadas hoy. Las que tienen la etiqueta `decision` o `mistake` salen una
  vez más en el siguiente inicio de sesión de cada agente, y con el [ayudante de IA](ai.md) activado
  las páginas se envían otra vez al modelo.
- Una solicitud de aprobación hecha para una de las páginas antes del cambio ya no se puede aplicar:
  el agente la pide de nuevo.

Fipni cuenta los caracteres que cada agente envía y recibe, por día, para el contador de tokens
de la persona: solo números, nunca el texto ([api.md](api.md)).
