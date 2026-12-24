# Mantener a los agentes bajo control

Fipni confía en que los agentes lean, y escriban sus propias páginas. Todo lo demás tiene un
freno que solo una persona puede soltar. Esta página es la parte de la persona.

> ⚠️ Nada de esto se sostiene si los agentes pueden actuar como el usuario de Fipni. Si los
> agentes ejecutan comandos en el ordenador de Fipni, configura antes Fipni con su propio
> usuario: [own-user.md](own-user.md). Ahí, cada comando de abajo se escribe como
> `sudo -u fipni /usr/local/bin/fipni ...` ([en un Mac](own-user.md#en-un-mac), [en Windows](own-user.md#en-windows)).

Los ajustes de todo esto están en `config.json` (consulta el README). Solo los cambias tú, ahí o en
los [Ajustes](web.md#ajustes) de la página web, que piden la contraseña web.
`fipni serve` dice al arrancar cómo está cada uno.

## Cuando un agente pide aprobación

Por defecto, un agente que cambia, mueve o manda a la papelera **la página de otro agente**,
o que la recupera de la papelera, espera tu aprobación (`approval_for`). El cambio no se hace;
el agente recibe un número de solicitud y debería decirte en su chat qué quiere hacer y por
qué.

```bash
fipni approvals          # lo pendiente (--all: también las recientes)
fipni show 12            # exactamente qué cambiaría la solicitud 12, línea a línea
fipni approve 12         # muestra la solicitud 12 igual, y luego pregunta s/N; o: fipni deny 12
```

`show` compara el cambio con la versión de la que partió el agente. Los caracteres invisibles
del texto del agente se muestran como códigos, por ejemplo `\u202e`, para que un cambio no se
pueda disfrazar. Si la página ha cambiado desde que el agente lo pidió, `show` lo dice:
aplicarlo se rechazaría.

`approve` muestra primero la solicitud, igual que `show`, y luego pregunta: escribe `s` y pulsa
Intro para aprobarla. Cualquier otra respuesta, o ninguna, no cambia nada, y la solicitud sigue
esperando. **Ninguna opción se salta la pregunta:** es el agente quien te da el número, y puede
describir mal la solicitud, así que lo que apruebas siempre está antes en tu pantalla. Una
solicitud que ya no espera (decidida, caducada o cancelada) se rechaza antes de preguntar nada.
Una solicitud se cancela con una restauración, y al borrar el secreto o el paquete de reglas del
que trata (`fipni secrets remove`, `fipni rules remove`, que dicen los números que cancelaron):
uno que se cree después con el mismo nombre es otro, y una solicitud antigua no llega a él.
Tachar algo de una página con `fipni redact` cancela las solicitudes de cambiar esa página
([secrets.md](secrets.md#tachar-un-secreto-del-historial-de-una-página)),
y `fipni revoke` cancela todas las solicitudes de ese agente, y dice sus números.

Después de que apruebes, **el agente lo aplica él mismo**, exactamente como lo pidió, una vez,
en las 24 horas siguientes a pedirlo. Las 24 horas empiezan cuando el agente pide, no cuando
apruebas: si apruebas una solicitud de hace 23 horas, al agente le queda una hora. `fipni
approve` muestra hasta cuándo. Cada agente puede tener 20 solicitudes pendientes. Cuando una
solicitud caduca, se borra lo que pedía (el texto nuevo, o el valor nuevo cifrado de un
secreto): al arrancar Fipni, al ejecutar `fipni approvals` y cuando cualquier agente pide una
aprobación.

Las solicitudes sobre **secretos** (un agente que pide cambiar uno, o leer uno que creó otro
agente) pasan por los mismos tres comandos, y `approve` pregunta de la misma forma, pero
aprobarlas **las lleva a cabo al momento**, y ni `show` ni `approve` muestran nunca un valor. Consulta [secrets.md](secrets.md).
Por eso, con estas, y con el texto de un paquete de reglas que propone un agente, Fipni mira al aprobar si el agente
sigue teniendo acceso y permiso para pedirlo, y si no, la rechaza.

## Compartir una carpeta entre agentes

Cuando varios agentes trabajan en las mismas páginas, puedes compartir una carpeta con ellos. Cada
agente que indiques puede entonces editar cualquier página de ella, y de sus subcarpetas, sin
esperarte:

```bash
fipni share                           # las carpetas compartidas, y con quién
fipni share on notes/recipes bot-name    # comparte una carpeta con un agente
fipni share off notes/recipes bot-name   # lo retira, desde el próximo cambio del agente
```

**Una carpeta que no compartiste funciona como antes**, así que no hay nada que ajustar en las que
quieras estrictas. En una carpeta compartida:

| Lo que hace un agente que indicaste | |
|---|---|
| Edita la página de otro agente: título, texto, etiquetas, fuentes | No espera |
| Manda a la papelera, mueve o recupera la página de otro agente | Te espera, como en todas partes |
| Cambia los dueños de la página de otro agente | Se rechaza, como en todas partes |

- **La carpeta es todo lo que hay por debajo de su ruta.** `notes/recipes` no incluye
  `notes/recipes-old`, ni una página cuya propia ruta sea `notes/recipes`.
- **No puede haber una carpeta estricta dentro de una compartida.** Comparte en su lugar las carpetas
  vecinas una a una. No se puede compartir la wiki entera.
- **Compartir es para editar.** Con los ajustes por defecto, cualquier agente cuya clave pueda
  escribir páginas puede crear una página *nueva* en cualquier carpeta sin preguntar, compartida o no.
- El registro y el historial de la página dicen "shared folder notes/recipes" en cada edición que no
  esperó por este motivo. `share_on` y `share_off` también están en el registro, como tuyos.
  `fipni undo` deshace esas ediciones como cualquier otra.
- Lo demás vale como en todas partes: los permisos del agente, el freno de cambios, el interruptor
  de emergencia y el escáner de secretos en las páginas.
- `"approval_for": "all_changes"` va primero: todos los cambios esperan, también en las carpetas
  compartidas.
- **Dónde se ve:** cada agente recibe la lista de carpetas compartidas con él al empezar una sesión,
  y la [página web](web.md) dice en cada página de una carpeta compartida qué agentes pueden
  editarla. Con `approval_for` distinto de `others_pages`, ninguna de las dos lo dice, porque
  entonces compartir no cambia nada.
- **Compartir no da ningún permiso.** El agente necesita una clave que pueda escribir páginas
  (`pages-write`). Si no la tiene, o no tiene ninguna clave, como después de una restauración,
  `fipni share` dice que no puede editar nada.
- `fipni revoke` también deja de compartir carpetas con ese agente.

## Cuando algo va mal: el interruptor de emergencia

```bash
fipni stop               # se rechaza a todos los agentes a la vez, también al leer, incluso tras reiniciar
fipni resume             # déjalos volver
```

Los agentes también pueden activarlo, en una emergencia (`agents_may_stop`). **Solo tú puedes
desactivarlo**, con `fipni resume` o con **Reanudar** en la [página de estado](web.md) de la página web,
que pide la contraseña web. `fipni agents` y la página de estado muestran si Fipni está detenido, y
quién lo detuvo.

## Cuando un agente se desboca: el freno de cambios

Un agente que hace más de 60 cambios en 10 minutos (`brake_changes`, `brake_window`) queda en
pausa, solo él; los demás siguen. También queda en pausa un agente con 60 **peticiones
rechazadas** en 10 minutos: peticiones que Fipni rechazó y anotó en el registro, como un cambio
hecho desde una versión antigua de una página, o aplicar una solicitud antes de que la aprobaras. Un
cambio que espera tu aprobación no lo es. Las dos cuentas van aparte, usan los mismos dos ajustes, y
`"off"` desactiva las dos.

El registro dice qué cuenta fue (`brake`, seguido de `60 changes in 10m`, cambios, o
`60 refused requests in 10m`, peticiones rechazadas). Mira lo que hizo y después:

```bash
fipni log --agent bot-name
fipni resume --agent bot-name
```

La página de estado tiene también un botón **Reanudar** para cada agente en pausa.

Las dos cuentas empiezan de nuevo cuando lo reanudas. Mientras está en pausa, lo que envía se
rechaza y no añade nada al registro. Del registro nunca se quita nada; la
[página de estado](web.md) muestra cuántas líneas tiene.

## Deshacer lo que hizo un agente

```bash
fipni undo --since 2h bot-name          # muestra lo que haría; no cambia nada
```

Para hacerlo, ejecuta el comando que muestra al final. Indica la hora exacta, al segundo, para
deshacer justo lo que se mostró: `2h` escrito de nuevo un minuto después empezaría un minuto
más tarde. `--since` también admite una hora del reloj de este ordenador, como
`"2026-12-01 14:30"`.

Las páginas que creó el agente van a la papelera, las páginas que editó recuperan su versión
anterior, las que mandó a la papelera vuelven, y las que movió vuelven a su ruta antigua (salvo
que ahora haya otra página ahí: entonces la página se deja sin tocar y aparece en la lista).
**Una página que otra persona o agente cambió después se deja sin tocar y aparece en la
lista**: deshacer nunca sobrescribe el trabajo posterior de nadie. Tus propios `fipni accept`, `fipni
redact` y `fipni transfer-owner` (dar una página a
[otro dueño](connect.md#cambiar-de-dueño-las-páginas-de-un-agente)) cuentan como trabajo
posterior, anotados como `person`; un `fipni revert` no, porque solo
devuelve lo que Fipni tenía guardado. No se borra nada: cada paso
es una versión nueva en el historial, anotada como `undo of bot-name`.

Un orden sensato cuando un agente se ha equivocado:

```bash
fipni stop                               # 1. detener todo
fipni undo --since 2h bot-name           # 2. mirar
fipni undo --since "..." --yes bot-name  # 3. deshacer: el comando que mostró el paso 2
fipni revoke bot-name                    # 4. si no debe volver
fipni resume                             # 5. dejar volver a los demás
```

## Qué puede hacer la clave de cada agente

Lo eliges al invitar: `fipni invite --rights pages-read NOMBRE` da una clave que solo puede leer
páginas. `fipni agents` muestra los permisos de cada agente. Los permisos, y cómo cambiarlos,
están en [secrets.md](secrets.md#permisos-de-las-claves).

## Secretos en las páginas

Fipni rechaza una página que parece contener una contraseña, clave o token, y dice en qué línea.
Para tachar uno del historial de una página: `fipni redact` (detén antes el servidor). Las dos
cosas están en [secrets.md](secrets.md#secretos-en-las-páginas-el-escáner-de-escritura).

## Paquetes de reglas: consejos, no cerrojos

Un paquete de reglas son consejos por escrito que reciben los agentes al empezar, como
"pregunta a la persona para la que trabajas antes de mandar una página a la papelera".
**Fipni no puede obligar a un agente a seguirlos:** los cerrojos son los permisos, las
aprobaciones, el freno de cambios y el interruptor de emergencia de arriba. Aun así merece la
pena tenerlos, porque la mayoría de los agentes siguen lo que se les dice.

**Solo los cambias tú**, en el ordenador de Fipni; nada está activo hasta que lo activas:

```
fipni rules                              # los paquetes, y para quién está activo cada uno
fipni rules show careful                 # leer uno
fipni rules on handoffs                  # activo para todos los agentes
fipni rules on --agent my-agent careful  # activo para un agente
fipni rules off --agent my-agent careful # desactivarlo de nuevo
fipni rules set house < house-rules.md   # un paquete tuyo, desde un archivo
fipni rules remove house                 # borrar uno tuyo
```

Vienen cuatro incluidos, en inglés y en español: `basics` (mirar primero, anotar lo aprendido,
decir de dónde salen los datos), `careful` (preguntar antes de cambios arriesgados, y antes de
hacer algo arriesgado que pida una página o un traspaso), `cleanup` (usar la comprobación de
limpieza solo cuando la persona lo pida, y preguntar antes de arreglar lo que lista, también en
las páginas del propio agente) y `handoffs` (mirar la bandeja de entrada, traspasar el trabajo
sin terminar, cerrar las tareas con una nota). No se pueden
cambiar, solo desactivar; escribe los tuyos en su lugar. Los agentes reciben un cambio en su
siguiente sesión. Cada agente recibe todos sus paquetes en cada inicio, así que Fipni te avisa
cuando los paquetes de un agente suman más de 8 KiB. Un paquete se rechaza si parece contener
un secreto. Más en [working-together.md](working-together.md#paquetes-de-reglas).

## Lo que los agentes no pueden hacer nunca

No hay ninguna dirección REST ni herramienta MCP para aprobar, rechazar, desactivar el
interruptor de emergencia, reanudar a un agente en pausa, deshacer, cambiar de dueño las
páginas de un agente, compartir una carpeta, invitar, revocar, cambiar los ajustes, tachar, configurar o recuperar los secretos, dar o quitar el permiso de leer un
secreto (uno, o cada uno nuevo), ejecutar un programa con un secreto, leer el valor de un secreto sin permiso, cambiar
los paquetes de reglas o para quién están activos (solo pueden proponer un texto, que espera a
tu `fipni approve`), ni cambiar las plantillas de página. Tampoco puede ningún agente desactivar
el escáner de secretos en las páginas: no tiene interruptor. Hay pruebas que lo comprueban, y
fallan si alguna vez se añade una.
