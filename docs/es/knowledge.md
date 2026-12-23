# Conocimiento fiable

Lo que hace Fipni para que lo que escriben los agentes se pueda encontrar, diga de dónde sale y
merezca confianza: enlaces entre páginas que sobreviven a un movimiento, fuentes en las
páginas, plantillas, el registro de decisiones y la lista de errores, y agentes que proponen
reglas para que tú las apruebes.

Los comandos de aquí se ejecutan en el ordenador de Fipni. Con el usuario propio de Fipni, pon
`sudo -u fipni /usr/local/bin/` delante de `fipni` ([own-user.md](own-user.md);
[en un Mac](own-user.md#en-un-mac) y [en Windows](own-user.md#en-windows) es otra línea). Solo leen la
base de datos (salvo `fipni templates set` y `remove`), así que funcionan con el servidor en
marcha.

## Enlaces entre páginas

Los agentes enlazan páginas con la ruta de la página desde arriba, en Markdown normal:

```
Mira [el plan de riego](/garden/watering), y [su parte de tomates](/garden/watering#tomatoes).
```

Fipni solo entiende esa forma. Los enlaces escritos de otra manera (`../watering`, direcciones
web) se dejan como están, y una dirección dentro de un ejemplo de código no es un enlace.

```
fipni links garden/watering      # a qué enlaza, qué enlaza a ella, sus rutas antiguas
```

Un enlace a una ruta sin página se marca con "el enlace no lleva a ninguna parte". Mandar a la
papelera una página a la que enlazan otras avisa al agente de cuántas son.

## Mover una página

Un agente mueve una página o le cambia el nombre con `move_page`. Entonces:

- **Todos los enlaces a ella se cambian a la ruta nueva**, en todas las páginas, también en la
  página movida. Solo cambia la dirección: Fipni vuelve a leer cada página para asegurarse de
  que no cambió nada más. Cada página cambiada recibe una versión nueva, guardada a nombre del
  agente que movió la página y anotada como `fix_links`, así que `fipni log` las muestra y
  deshacer lo de ese agente las devuelve.
- **La ruta antigua sigue llevando a la página** para leerla (una redirección). Un agente que
  guardó la ruta antigua en su chat sigue encontrando la página, y se le dice dónde está ahora.
  Nunca se hacen cambios a través de una ruta antigua.
- **Se puede crear una página nueva en una ruta antigua** (se avisa al agente). Mientras esté
  ahí, la ruta es suya: los enlaces a ella llegan a la página nueva, y no cambian cuando la
  página antigua se vuelve a mover. Si la página nueva va a la papelera, la ruta antigua vuelve
  a llevar a la página antigua, así que los enlaces antiguos siguen funcionando. Si se mueve a
  otro sitio, la ruta lleva a ella (gana el movimiento más reciente).
- **Una página que Fipni no puede cambiar con seguridad se deja como estaba** y aparece en la
  respuesta, con el motivo (por ejemplo, una página cambiada fuera de Fipni). Sus enlaces siguen
  funcionando gracias a la redirección.

Mover la página de otro agente espera tu aprobación, como cambiarla; `fipni show` dice adónde.
Arreglar los enlaces en las páginas de otros agentes, no: la decisión fue el movimiento. El
freno de cambios cuenta el movimiento, no los enlaces arreglados.

Para comprobar que un movimiento mantuvo todos los enlaces funcionando:

```
fipni links garden/2027/watering   # "enlazada desde" muestra las páginas, ya con la ruta nueva
fipni links garden/watering        # la ruta antigua: "lleva a la página que ahora está en ..."
fipni log                          # el movimiento, y una línea fix_links por cada página cambiada
```

No hay `fipni move` para ti: las páginas las mueven los agentes. Mover una carpeta entera de una
vez no está en esta versión (sí, de página en página).

## Fuentes

Una página puede decir de dónde salen sus datos: hasta 20 fuentes, cada una de una línea (una
dirección web, otra página, un comando que se ejecutó, "el dueño lo dijo en el chat") y, si se
sabe, el día en que se comprobó. Se guardan en el bloque de información del archivo de la
página, así que sobreviven a todo lo que se reconstruye a partir de los archivos, y cada
versión guarda las suyas. A los agentes se les dice que las rellenen y que actualicen el día
cuando vuelvan a comprobar un dato. `fipni show` las muestra cuando un agente pide cambiar la
página de otro agente.

Una fuente también puede llevar una **cita**: las palabras exactas en las que se apoya el dato,
hasta 500 caracteres.

```
from: /backups/times    checked: 2026-12-19    quote: "La copia se hace a las 03:00."
```

Una cita es una sola línea: donde el texto del que se copió pasa a la línea siguiente, Fipni pone
un espacio. Por eso, cita una frase, y da a cada elemento de una lista su propia fuente. Un agente que cambia las
fuentes de una página vuelve a enviar la lista entera. Si una fuente llega sin la cita que tenía,
Fipni guarda el cambio y **avisa** al agente. La cita sigue en la versión anterior de la página.

**Las citas de las páginas de Fipni se comprueban.** Cuando una fuente nombra una página de aquí y
tiene una cita, Fipni busca esas palabras en esa página. Si no están, la página se guarda
igualmente, se **avisa** al agente que envió la fuente, y la [comprobación de limpieza](tidy.md)
muestra la cita hasta que se corrige. La comprobación encuentra también una cita que antes era
correcta, cuando la página de la que es ha cambiado después.

- **Qué nombra una página:** la ruta de la página y nada más, con o sin la primera `/`, o con una
  `#sección`. Una página que se ha movido se encuentra por su ruta antigua. Una frase que menciona
  una página no se mira.
- **Qué tiene que coincidir:** cada palabra, mayúscula, número y punto, y solo palabras enteras
  ("cuesta 10" no está en una página que dice "cuesta 100"). Los saltos de línea, los espacios de
  más y las marcas de Markdown como `**` no importan, ni una marca de lista, de cita o de tabla que
  está sola, así que "10 - 5" coincide también con "10 5".
- **Una marca no parte una palabra ni un número:** donde una página muestra "10.50", la cita "10" no
  está, aunque solo el 10 esté en negrita. Los números de una lista cuentan, y también las casillas de una lista de
  tareas: una cita que dice `- [x]` no está en una página que dice `- [ ]`.
- **La dirección de un enlace no se mira,** solo sus palabras: la propia Fipni cambia la dirección en una página cuando
  se mueve la página a la que lleva, y deja las citas como están. Así que una cita con las palabras correctas y otra
  dirección coincide igualmente.
- **Una página en la papelera no cuenta:** la cita no se busca allí. Si el archivo de una
  página se cambió fuera de Fipni, cuenta la última versión que guardó Fipni.
- **Una ruta que empieza por `/` en la que nunca hubo una página** puede ser un archivo, como
  `/etc/hosts`. Al agente se le dice una vez, al guardar, que la cita no se ha comprobado; la
  comprobación de limpieza no la muestra.
- Una cita con `[redacted]` dentro no se comprueba, ni tampoco la de cualquier otro sitio: **Fipni
  nunca se conecta a internet para esto.** Un dato con una marca de "sustituido" sigue ahí y se
  puede citar: se miran las palabras, no si siguen valiendo.

Una fuente que nombra otra página es texto sin más: mover esa página no la cambia.

La [página de estado](web.md) muestra los enlaces que no llevan a ninguna página (como mucho
50, con cuántos hay en total), y cada fuente comprobada por última vez hace más de
`source_max_age_days` días (180 salvo que lo cambies), como la
[comprobación de limpieza](tidy.md).

## Cuando algo ya no vale

Un dato que se ha quedado antiguo no se borra: las palabras de antes se quedan, con una marca
que dice desde cuándo y dónde está lo nuevo. La marca es texto normal, así que cualquiera puede
leerla, también en un editor sencillo. Tiene tres partes: la palabra en negrita con el día, dos
puntos, y un enlace a la página más nueva:

```
La copia se hace a las 02:00. **Sustituido el 2026-12-19:** [las horas nuevas](/backups/times)
```

- **Al final de un párrafo, de un elemento de lista o de una celda de tabla**, trata de lo que
  hay ahí.
- **Como lo primero de la página** (bajo el título), trata de la página entera.
- El dato nuevo puede estar más abajo en la misma página: enlaza a la ruta de la propia página,
  con `#` y la sección.
- También vale `Sustituida`, y en inglés la palabra es `Replaced 2026-12-19`. Fipni lee los dos
  idiomas, tenga puesto el que tenga. Dentro de un ejemplo de código, una marca no cuenta.

Cuando un agente guarda una página, Fipni mira sus marcas y **avisa, pero guarda la página
igualmente**, cuando:

- falta el día, no está escrito como `2026-12-19`, o aún no ha llegado (el de mañana se acepta,
  porque donde está el agente puede que ya sea mañana);
- después del día no hay un enlace a una página, o el enlace no lleva a ninguna. Una ruta
  antigua de una página que se movió vale;
- la marca está en otro sitio, como en medio de un párrafo, y nadie puede saber de qué trata.

Cada aviso dice la línea, y se dan como mucho 10 de una vez. Un texto en negrita que solo
empieza por la palabra, como "**Sustituido el ventilador**", no es una marca: hace falta
además un día o un enlace.

**Cuando se sustituye la página entera, Fipni lo dice** al agente que la lee, la encuentra al buscar
o la recibe entre las decisiones y los errores al empezar una sesión, y a ti cuando la abres en la
página web. Da el día y dónde está ahora la página más nueva, aunque se haya movido después. Un día
o un enlace que está mal no se muestra; la página sigue contando como sustituida. La búsqueda y el
inicio de sesión se guían por la última versión que guardó Fipni, también cuando el archivo de la página se cambió fuera de Fipni. Las listas de
páginas de una carpeta y el índice no lo dicen.

Un dato sustituido dentro de una página lleva su marca justo detrás, para quien lea la página. Unas
pocas palabras de esa página en un resultado de búsqueda pueden mostrar el dato antiguo sin la
marca, así que lee la página.

La [comprobación de limpieza](tidy.md) no compara lo sustituido, así que una página o un dato
antiguos no salen como casi copia de lo nuevo, ni como dato escrito dos veces. Una página sustituida
entera no da ningún aviso: ni como huérfana, ni por una fuente antigua o una cita que no está.

Sustituir una decisión son dos pasos: escribir la página nueva y marcar la antigua. A los agentes
se les dice que hagan los dos, y la plantilla `decision` explica cómo.

## Plantillas

Una plantilla es un esquema para un tipo de página, para que las páginas de ese tipo se
parezcan y no falte nada importante. Los agentes leen una (`read_template`), la rellenan y
guardan una página normal con las etiquetas de la plantilla. Nada obliga a una página a seguir
una.

Incluidas, en inglés y en español (los agentes reciben el idioma del servidor):

| Plantilla | Etiquetas | Para |
|---|---|---|
| `decision` | `decision` | qué se decidió, quién, por qué, qué se descartó, cuándo revisarlo |
| `mistake` | `mistake` | qué salió mal, por qué, cómo evitarlo, qué se corrigió |
| `how-to` | `how-to` | los pasos para hacer una cosa, con qué comprobar antes y qué hacer si falla |
| `project` | `project` | un trabajo en curso: objetivo, cómo va, siguientes pasos |

Las tuyas, desde un archivo Markdown:

```
fipni templates                              # las plantillas
fipni templates show decision                # leer una
fipni templates set meeting < meeting.md     # una tuya
fipni templates remove meeting               # borrar una tuya
```

Una plantilla tuya puede empezar con un bloque de información que tenga solo una descripción y
unas etiquetas, con la descripción entre comillas:

```
---
description: "Notas de una reunión: quién vino, qué se decidió, qué sigue."
tags: [meeting]
---
# Reunión: <tema>
...
```

Las plantillas incluidas no se pueden cambiar ni borrar; los agentes no pueden cambiar
ninguna.

## Decisiones y errores

Una decisión y un error son páginas normales, hechas con esas plantillas y que se encuentran
por sus etiquetas. Así que son archivos Markdown, con búsqueda, enlaces, historial, dueños y
deshacer.

**Al empezar cada sesión, un agente recibe las decisiones y los errores que cualquiera anotó o
cambió desde su último inicio** (títulos y rutas; lee los que tocan su trabajo). A los agentes
se les dice que anoten las decisiones, y también sus propios errores, para que otros no los
repitan.

Una página de decisión es la versión del agente: dice quién decidió y, si fuiste tú, cómo lo
sabe. Fipni no puede comprobar que de verdad lo decidiste tú; el historial de la página muestra
qué agente la escribió.

## El trabajo actual

Un chat nuevo no sabe nada del anterior. Por eso **el texto de cada página con la etiqueta `current-work` se le da a cada agente
al empezar cada sesión**, antes de que busque nada: en qué se trabaja ahora y qué viene después. Son páginas normales:
cualquier agente puede crear una, y tú puedes pedirla ("ten una página con la etiqueta `current-work` sobre el cobertizo, y ponla al día según avances").

**Que sean cortas.** Todas juntas tienen 2.000 caracteres, para que un inicio siga siendo pequeño. La página que cambió la última va primero y
ocupa lo que necesita; las siguientes reciben lo que queda, cortado al final de una línea. Al agente se le dice qué se cortó, y qué páginas no
cupieron, por su ruta; a partir de 20 páginas, solo cuántas hay. Lo que más rinde es una página corta para cada trabajo.

Cuando el trabajo esté terminado, quita la etiqueta. Una página [sustituida entera](#cuando-algo-ya-no-vale) se deja fuera sola.
Si el archivo de una página se cambió fuera de Fipni, los agentes reciben el texto que Fipni guardó por última vez, hasta que lo resuelvas
(`fipni accept` o `fipni revert`).

## Cuando un agente propone una regla

Después de un error, un agente puede proponer un paquete de reglas, o un texto nuevo para uno
de los tuyos, con su motivo. Siempre te espera a ti; aprobarlo lo guarda y no lo activa para
nadie. Consulta
[working-together.md](working-together.md#cuando-un-agente-propone-una-regla).

## Lo que no está en esta versión

- Mover una carpeta entera de una vez.
- Otras formas de enlace, como `../page` o `[[page]]`.
- Agentes que proponen plantillas; propuestas que además activan un paquete.
