# La comprobación de limpieza

Con el tiempo, una base de conocimiento acumula desorden: una página escrita dos veces, un
dato copiado en dos páginas que algún día no coincidirán, una línea que una importación puso en
cada página, una página a la que no lleva nada,
una tarea que nadie terminó, una fuente que nadie ha comprobado en años, una cita que su página no dice. La comprobación de
limpieza los encuentra y los lista. **Solo informa: nunca cambia, mueve ni manda a la papelera
una página o una tarea.** Arreglarlo es cosa tuya y de los agentes.

Solo se ejecuta cuando alguien la pide: cuando abres la [página de estado](web.md), cuando
ejecutas `fipni tidy`, o cuando un agente la pide (`tidy_check` por MCP, `GET /api/v1/tidy` por
REST: [api.md](api.md#la-comprobación-de-limpieza)). No hay horario. Las tres dan los mismos
avisos.

## Qué encuentra

| Aviso | Qué significa | Qué lo suele arreglar |
|---|---|---|
| **Página huérfana** | Ninguna otra página enlaza a ella, por su ruta o por una ruta antigua. Un enlace de la página a sí misma, o desde la papelera, no cuenta | Un enlace a ella desde la página que trata su tema, o mandarla a la papelera si ya no hace falta. Una página de arriba, como un índice de otras páginas escrito a mano, es huérfana por naturaleza: descártala |
| **Casi copia** | Dos páginas que comparten la mitad o más de sus grupos de 3 palabras (tres palabras seguidas): lo más probable, una página escrita dos veces | Conservar la página a la que enlazan las demás, añadirle lo que solo tiene la otra, arreglar los enlaces a la otra y después mandarla a la papelera |
| **Tarea parada** | Sin terminar (abierta, o tomada por un agente) y sin cambios desde hace más de `todo_stale_days` días (30 si no lo cambias) | Terminarla, devolverla o cancelarla: solo el agente que creó una tarea puede cancelarla |
| **Fuente antigua** | Una fuente de una página comprobada por última vez hace más de `source_max_age_days` días (180 si no lo cambias). Las fuentes sin fecha no cuentan | Comprobar el dato otra vez y actualizar la fecha `checked` de la fuente, o corregir la página si el dato ha cambiado |
| **Cita que no está** | Una fuente nombra una página de Fipni y la cita, pero esas palabras no están, o ya no están, en esa página, o la página está en la papelera ([knowledge.md](knowledge.md#fuentes) dice qué tiene que coincidir). Las citas de cualquier otro sitio no se comprueban | Leer la página que nombra: copiar las palabras exactas o, si la página ya no lo dice, comprobar si el dato sigue valiendo |
| **Dato escrito dos veces** | Una frase en 2 a 4 páginas, igual o casi: 7 palabras o más de cada 10 en común, en frases de 8 palabras o más fuera del código, los títulos y los comentarios. Un aviso por cada dato, con todas las páginas en las que está | Dejar el dato en una página y enlazarlo desde las demás, para que no puedan dejar de coincidir |
| **Línea en 5 páginas o más** | La misma frase, o casi, en 5 páginas o más: lo más probable, texto repetido, como un aviso que una importación puso en cada página. Un aviso por cada línea, con 3 de sus páginas y cuántas hay en total | Nada, si debe estar ahí: descártalo. Si es un dato, déjalo en una página y enlázalo |

Cada lista muestra como mucho 50, las más antiguas o más parecidas primero, y dice cuántas hay
en total.

**Una carpeta de huérfanas es una sola línea.** Cuando una carpeta tiene 10 páginas huérfanas
o más, y son al menos la mitad de sus páginas, se lista una vez, con cuántas de sus páginas son
huérfanas y 3 de ellas, en vez de una línea por página. Las páginas de sus subcarpetas cuentan
con las suyas, y la línea es para la carpeta más alta que cumple: una importación repartida en
`import/a/` (6 páginas) e `import/b/` (7) es una línea para `import/`. Las páginas de arriba, en
ninguna carpeta, son siempre una línea cada una. Las carpetas van primero, la de más huérfanas
primero, y después las páginas sueltas; una línea de carpeta cuenta como una de las 50.

- Los límites (la mitad de los grupos de 3 palabras para una casi copia, 7 palabras de cada 10
  para un dato) se midieron con páginas reales e inventadas antes de elegirlos, y son fijos, no
  ajustes. En esa medida, dos páginas hechas con la misma [plantilla](knowledge.md#plantillas)
  quedaron muy por debajo del límite.
- Dos páginas que comparten un esquema y se diferencian en como mucho 4 palabras por lado,
  como dos páginas `*-start-here` de temas distintos, no se listan como casi copias, ni por
  las palabras ni por el significado del ayudante de IA, siempre que cada una de esas palabras
  sea el tema de la página: está en su título, en su primer encabezado o en la última parte de
  su ruta. Las páginas que no comparten ninguna palabra, como dos páginas vacías, no comparten
  esquema. Una frase que solo está en páginas así no se
  lista como dato escrito dos veces. Una copia de verdad, una copia en la que luego se cambió
  un dato (como `02:00` por `03:00`), y un dato copiado en dos páginas por lo demás distintas,
  se siguen listando.
- **El mismo dato escrito con otras palabras no se encuentra.** La comprobación compara
  palabras, no significados.
- Con el [ayudante de IA](ai.md) activado, las páginas que encuentra parecidas por el
  significado se añaden a las casi copias, marcadas así. Los datos escritos dos veces solo se
  encuentran por palabras, con el ayudante activado o no.
- Las redacciones un poco distintas de un mismo dato son un solo aviso, cuando cada una se
  parece al menos a otra. `fipni tidy` muestra cada redacción (como mucho 4) y cuánto se
  parecen las dos menos parecidas.
- Un dato, o una línea, cuyas páginas son todas casi copias entre sí por palabras no se lista:
  ya comparten la mayoría de las frases. Vale también aunque hayas descartado la casi copia.
- **Una página [sustituida entera](knowledge.md#cuando-algo-ya-no-vale) no da avisos.** Se conserva para
  leerla, no para mantenerla al día: nunca es huérfana, y sus fuentes y citas no se comprueban. Tampoco
  cuenta entre las páginas de una carpeta, así que "12 de sus 12 páginas son huérfanas" habla solo de
  páginas que siguen valiendo. Sus enlaces sí cuentan, así que la página nueva a la que lleva no es
  huérfana. Si quitas la marca, sus avisos vuelven; uno que habías descartado sigue descartado, salvo una
  casi copia: esa vuelve a salir tras cualquier cambio en una de sus páginas, y la marca es uno.
- Un dato sustituido en una página que sigue valiendo no se compara: es normal que se parezca a lo
  nuevo. Lo demás de su página se sigue comprobando.

## Ejecutarla

En el ordenador de Fipni, como el usuario con el que funciona Fipni (con
[su propio usuario](own-user.md), pon `sudo -u fipni /usr/local/bin/` delante de `fipni`;
[en un Mac](own-user.md#en-un-mac) y [en Windows](own-user.md#en-windows) es otra línea):

```bash
fipni tidy                 # como mucho 50 de cada tipo
fipni tidy --all           # todos los avisos, y todas las páginas de cada carpeta de huérfanas
fipni tidy --kind orphan   # solo un tipo: orphan, near_copy, stale_todo, old_source,
                          # missing_quote, fact_twice o boilerplate
```

Las dos opciones se pueden usar juntas. La página de estado y la comprobación de los agentes
muestran siempre como mucho 50 de cada tipo; donde se corta una lista, dicen cuántos más hay y
que `fipni tidy --all` los muestra.

Funciona mientras el servidor está en marcha, y no cambia nada. Muestra algo así (páginas
inventadas):

```text
La comprobación de limpieza. Solo informa: no se ha cambiado nada.

Páginas huérfanas, a las que no enlaza ninguna otra página (83: 1 carpeta(s), una línea cada una, y 3 página(s) sueltas), las carpetas primero:
  o-0b3c9e51  carpeta "import/": 80 de sus 80 páginas son huérfanas, como "import/page-001", "import/page-002" y "import/page-003"
  o-36ec704a  "howto/restart-backups"  (cambiada el 2026-12-09 16:35)
  o-200bc196  "notes/backup-restart-copy"  (cambiada el 2026-12-09 16:35)
  o-3fd55cf0  "index-of-hosts"  (cambiada el 2026-12-09 16:35)

Casi copias (1), las más parecidas primero:
  n-608ef682  "howto/restart-backups" y "notes/backup-restart-copy"  (0.829 de sus grupos de 3 palabras en común)

Tareas paradas, sin terminar y sin cambios desde hace más de 30 días (1), las más antiguas primero:
  t-0f99b04f  #1 "Replace the old NAS disk"  (abierta, 40 días)

Fuentes antiguas, comprobadas hace más de 180 días (1), las más antiguas primero:
  s-9ac27d3f  "hosts/nas": "the router admin page"  (comprobada el 2020-01-01, hace 2534 días)

Citas que no están en la página de Fipni que nombran (1), por página:
  q-4c1d77e0  "hosts/nas", de "/schedule/nightly": "The weekly backup starts at three."

Datos escritos dos veces, en 2 a 4 páginas (1), los más parecidos primero:
  f-f82b3947  en 2 páginas, "hosts/nas" y "schedule/nightly"; las mismas palabras:
      "The NAS wakes from sleep every night at two to run the weekly backup of the laptop."

Líneas en 5 páginas o más, probablemente texto repetido (1), las de más páginas primero:
  b-5d0e81c7  en 93 páginas, como "guides/backups", "guides/router" y "import/page-001":
      "This page was brought in from the old wiki and may be out of date."
```

Cada aviso tiene un **código**: una letra para el tipo (`o` página o carpeta huérfana, `n` casi
copia, `t` tarea parada, `s` fuente antigua, `q` cita que no está, `f` dato escrito dos veces, `b` una línea en 5
páginas o más) y 8 caracteres más. Un aviso conserva su código de una vez a la siguiente, y
cuando se mueve una página. El texto que escribieron los agentes (títulos, fuentes, frases) se muestra entre comillas, para que no pueda
hacer trucos con tu terminal.

La comprobación lee la copia que Fipni guardó de cada página, igual para los agentes, en la página de estado y con
`fipni tidy`. De un archivo de página que se cambió a mano, fuera de Fipni, avisan Fipni al arrancar y `fipni check`
([problems.md](problems.md)); lo que se cambió cuenta aquí cuando lo hayas aceptado.

## Descartar un aviso

Algunos avisos están bien: una página de arriba a la que no debe enlazar nada, dos páginas que
con razón dicen lo mismo. Oculta uno con su código:

```bash
fipni tidy dismiss o-3fd55cf0      # ocultarlo
fipni tidy undismiss o-3fd55cf0    # volver a mostrarlo
fipni tidy dismiss o-3fd55cf0 n-91c2e07b s-5a4410de    # ocultar varios a la vez
```

Los dos admiten todos los códigos que quieras. Fipni los busca todos antes: **si uno no es correcto, no
se cambia nada**, tampoco con los que están bien, y la respuesta nombra todos los incorrectos. Quítalos
o corrígelos, y ejecuta la orden otra vez.

- Un aviso descartado sigue oculto **solo mientras no cambie nada de lo que trata**. Cuando
  cambia una de sus páginas, o su tarea, vuelve a aparecer, con el mismo código: el cambio
  puede haberlo convertido en un problema real. Descártalo otra vez si sigue bien. Cambiar de dueño una
  página con `fipni transfer-owner`
  ([connect.md](connect.md#cambiar-de-dueño-las-páginas-de-un-agente)) no cuenta como cambio.
- **Un dato escrito dos veces depende de sus palabras, no de sus páginas.** Los demás cambios de
  sus páginas no lo hacen volver, así que una página que recibe una línea cada día no molesta.
  Vuelve a aparecer cuando cambian las palabras del dato en una de sus páginas (una dice ahora
  05:00 y la otra 02:00), cuando otra página empieza a decirlo, o cuando una de 3 o 4 páginas
  deja de decirlo. Entonces suele tener el mismo código, pero no siempre. Si las páginas no
  coincidían y ahora todas dicen lo que decía la mayoría, sigue oculto: no queda nada que
  resolver. Cambiar solo las mayúsculas, la puntuación o el orden de las palabras normalmente no
  lo hace volver, porque la comprobación compara qué palabras tiene una frase.
- **Una cita que no está depende de sus propias palabras:** vuelve a aparecer solo cuando cambia la
  cita, o de dónde dice que es. Los demás cambios, de su página o de la página que nombra, no la
  hacen volver. Si las palabras vuelven a esa página y más tarde se pierden otra vez, sigue oculta:
  usa `undismiss` para verla de nuevo.
- **Una fuente antigua depende de sí misma, no de su página:** vuelve a aparecer solo cuando cambia de
  dónde es, el día en que se comprobó o su cita. Los demás cambios de la página no la hacen volver. Una
  fuente que se comprueba otra vez sale de la lista, porque ya no es antigua; cuando el día nuevo
  también es demasiado antiguo, vuelve a aparecer, porque lo que descartaste fue la comprobación
  anterior. Si una página nombra el mismo sitio en varias fuentes, todas tienen un solo código, y
  descartarlo las oculta todas; cuando una de ellas cambia, solo esa vuelve a aparecer.
- **Una línea en 5 páginas o más no vuelve con ningún cambio:** una vez descartada, sigue oculta
  hasta que la vuelvas a mostrar, aunque haya páginas que ganen o pierdan la línea. Así el aviso
  de una importación no molesta mientras repasas las páginas.
- **También una carpeta de huérfanas:** descartada, oculta todas las huérfanas de la carpeta y
  de sus subcarpetas, también las que lleguen después, hasta que la vuelvas a mostrar. Descartar
  sola una página de una carpeta la quita primero: la línea de la carpeta dice entonces 79 de 80.
- **Y también una página huérfana:** editar una página no la hace menos huérfana, así que sigue
  oculta hasta que la vuelvas a mostrar. Si otra página enlaza a ella más tarde, deja de ser
  huérfana, y solo vuelve a aparecer si lo vuelve a ser y la vuelves a mostrar.

| Aviso | Sigue oculto hasta que |
|---|---|
| una página huérfana | la vuelvas a mostrar |
| una carpeta de huérfanas | la vuelvas a mostrar; oculta las huérfanas de la carpeta, también las que lleguen después |
| un dato escrito dos veces | cambien sus palabras en una de sus páginas, o ya no esté en las mismas páginas |
| una cita que no está | cambie la cita, o de dónde dice que es |
| una línea en 5 páginas o más | la vuelvas a mostrar, aunque haya páginas que ganen o pierdan la línea |
| una fuente antigua | cambie la propia fuente: de dónde es, el día en que se comprobó o su cita |
| una casi copia, una tarea parada | cambie una de sus páginas, o su tarea |
- Las mayúsculas y los espacios del código no importan. Descartar un aviso dos veces no guarda
  nada la segunda vez, y no es un código incorrecto; tampoco lo es repetir un código en la misma
  orden: cuenta una vez. Un código que no tiene ningún aviso se rechaza, y también volver a mostrar
  uno que no está descartado.
- `fipni tidy`, la página de estado y la comprobación de los agentes no incluyen los avisos
  descartados, y dicen cuántos hay ocultos. Los agentes solo ven ese número: nunca los códigos.
- Cada vez que descartas o vuelves a mostrar uno queda en el registro (`fipni log`), como
  `person`: una línea por cada código.

### Datos descartados antes del 2026-12-19

Hasta entonces, cualquier cambio en una de sus páginas hacía volver un dato descartado. Tus
descartes se conservan, y no tienes que hacer nada:

- **Dicho con las mismas palabras en todas las páginas:** la regla nueva vale desde ya. Uno que
  volvió solo por otros cambios queda oculto otra vez.
- **Dicho con varias redacciones:** vuelve a aparecer una vez más, cuando cambie una de sus
  páginas. Descártalo otra vez y valdrá la regla nueva. Lo guardado no dice qué página decía
  qué.

### Fuentes antiguas descartadas antes del 2026-12-20

Hasta entonces, cualquier cambio en su página también hacía volver una fuente antigua descartada. Tus
descartes se conservan, y no tienes que hacer nada: cada uno vale hasta el próximo cambio de su
página, y entonces el aviso vuelve a aparecer una vez más. Descártalo otra vez y valdrá la regla nueva.
Lo guardado no dice qué día se había comprobado la fuente entonces.

### Avisos descartados antes del 2026-12-14

Antes de ese día, un dato escrito dos veces era un aviso por cada pareja de páginas que lo tenía,
así que un aviso de importación en 93 páginas daba 4.278 avisos. **Esos descartes ya no
coinciden con nada:** cada dato aparece ahora una vez, como un solo aviso con un código nuevo.
Descártalo otra vez si sigue bien. Los descartes antiguos se quedan en la base de datos, sin
usar y sin hacer daño; `fipni tidy undismiss CÓDIGO` todavía quita uno, con su código antiguo.

**Las páginas huérfanas se conservan:** sus códigos no han cambiado, y una huérfana descartada
coincide ahora solo por su código. Así, una huérfana que descartaste antes, y que volvió
a aparecer porque se editó su página, vuelve a quedar oculta.

**Solo tú puedes descartar.** Ninguna dirección REST ni herramienta MCP lo hace. En la página
de estado, mientras tienes la sesión abierta, cada aviso tiene un botón **Descartar**: oculta ese
aviso igual que `fipni tidy dismiss`. Ver la página web sigue sin cambiar nada.

## Arreglar lo que encuentra

La comprobación nunca arregla nada, y no tienes ningún comando para editar el texto de una
página: se lo pides a un agente. El paquete de reglas incluido `cleanup` dice a los agentes cómo
trabajar con los avisos: usar la comprobación solo cuando la pidas, leer las páginas, decirte
qué cambiarían y por qué, y esperar tu sí, también en sus propias páginas. Actívalo para todos
los agentes, o para uno:

```bash
fipni rules on cleanup
fipni rules on --agent my-agent cleanup
```

Más sobre los paquetes de reglas en [working-together.md](working-together.md#paquetes-de-reglas).
Los agentes lo arreglan con las herramientas de siempre y con las reglas de siempre: cambiar o
mandar a la papelera la página de otro agente espera tu `fipni approve` ([safety.md](safety.md)).
Para una tarea parada de un agente que ya no está, en esta versión no tienes ningún comando para
cancelarla: descártala.

## Ajustes

Dos ajustes en `config.json`, que pregunta el [asistente de configuración](setup.md) y que están en
los [Ajustes](web.md#ajustes) de la página web:

- `todo_stale_days` (30, como mucho 36500): cuándo una tarea sin terminar cuenta como parada.
- `source_max_age_days` (180): cuándo una fuente cuenta como antigua.

Los límites de las casi copias y de los datos no son ajustes.

## Lo que no hace

- Cambiar, mover o mandar a la papelera nada, ni enviar nada a ningún sitio. Con el ayudante de
  IA activado, usa los números que el ayudante ya guardó y nunca pregunta al modelo.
- Ejecutarse sola: no hay horario.
- Mirar la papelera, las versiones antiguas de las páginas o los secretos.
- Encontrar el mismo dato escrito con otras palabras.
