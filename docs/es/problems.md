# Cuando `fipni check` encuentra un problema

`check` solo informa. Nunca cambia una página; solo guarda su resultado (cuándo, y qué
encontró) para la página de estado, igual que la comprobación de cada arranque y la de cada
copia de seguridad. **Detén el servidor antes de ejecutar `check`, `reindex`, `accept` o `revert`.** Añade `--data CARPETA`
si tus datos no están en `~/.fipni`. Ejecuta estos comandos con el mismo usuario con el que
funciona Fipni.

Antes de arreglar algo que te importe, haz una copia de seguridad con `fipni backup`
(consulta [backups.md](backups.md)).

`accept RUTA` usa la ruta de la página, no el nombre del archivo: para
`pages/garden/plan.md` es `garden/plan`. Para un archivo en `trash/<id>/...`, `revert` usa el
`<id>`.

Fipni informa en el idioma con el que se ejecuta; aquí van las frases en español.

| Informe | Qué significa | Qué puedes hacer |
|---|---|---|
| cambiado fuera de Fipni | Otra cosa editó el archivo | `fipni accept RUTA` conserva el archivo como una versión nueva. `fipni revert RUTA` recupera la versión de Fipni. |
| falta el archivo | El archivo se borró o se le cambió el nombre | `fipni revert RUTA` (o el ID, si estaba en la papelera) lo recupera. |
| Fipni no tiene registro de este archivo | Alguien añadió un archivo a mano, o se perdió la base de datos | Un archivo que añadiste en `pages/`: `fipni accept RUTA`. Base de datos perdida: `fipni reindex`. |
| la copia guardada de la versión actual falta o está dañada | La copia de reserva en `revisions/` está mal | Si el archivo de la página está bien (sin otro informe sobre él), saca la copia mala de la carpeta de datos y copia el archivo de la página con ese nombre. Hasta entonces no se hace ningún cambio en esa página (editarla, moverla, mandarla a la papelera o sacarla de ella, arreglar sus enlaces tras un movimiento, `fipni undo`, `fipni redact`), y Fipni no arregla nada por su cuenta. |
| se interrumpió un cambio y no se puede resolver automáticamente | Hubo un fallo y los archivos no coinciden ni con el estado anterior ni con el nuevo | Mira más abajo. La página no se puede cambiar hasta entonces. |
| no es un archivo normal | Hay un enlace o un archivo especial en la carpeta de datos | Sácalo de la carpeta de datos y vuelve a comprobar. |
| la base de datos está dañada o no se pudo leer (`fipni.db`) | La comprobación rápida de SQLite no pasa: una parte del archivo está mal, a menudo porque falla el disco | Mira "Base de datos dañada" más abajo. |
| la copia de la base de datos hecha para una copia de seguridad está dañada o no se pudo leer (`fipni.db`) | La base de datos está bien, pero no la copia que entró en la última copia de seguridad | Ejecuta `fipni backup` otra vez. Si vuelve a pasar, sospecha del disco donde está la carpeta de datos. |
| hay en revisions/ versiones guardadas más nuevas que la base de datos de Fipni | La base de datos es más antigua que los archivos, como después de volver a un Fipni anterior: no se puede guardar ninguna versión nueva de la página | `fipni revert RUTA` (o el ID, para una página en la papelera) las mueve a `conflicts/` y nombra cada una. Si la página también se cambió fuera de Fipni y quieres ese cambio, usa `fipni accept RUTA`. Mira "Después de volver a un Fipni anterior", abajo. |

Siempre que `accept` o `revert` sustituyen un archivo, la otra versión se guarda en
`conflicts/`. Fipni nunca borra nada de ahí.

## Después de volver a un Fipni anterior

Con la base de datos guardada ([backups.md](backups.md#volver-a-una-versión-anterior-de-fipni)), una
página editada desde la actualización aparece como cambiada fuera de Fipni, y sus versiones guardadas
de después de la actualización siguen en `revisions/` (un Fipni del 2026-12-20 o posterior, desde el primero público, también las señala). Fipni
nunca escribe encima de una versión guardada, así que no se puede guardar ninguna nueva mientras estén ahí.

- **Desde entonces,** `fipni accept` y `fipni revert` mueven primero esas versiones posteriores a
  `conflicts/`, nombran cada una y luego hacen lo de siempre. No se borra nada.
- **Antes del 2026-12-20,** ninguno de los dos comandos arregla del todo esa página. Se queda como está, sin
  perder nada, hasta que un Fipni más nuevo ejecute uno de ellos.
- **Una página recuperada con `revert` por un Fipni anterior al 2026-12-20** coincide con la base de datos,
  pero el siguiente cambio de un agente en ella se rechaza ("... ya existe con otro contenido").
  La comprobación de un Fipni más nuevo la señala ("hay en revisions/ versiones guardadas más nuevas"); ejecuta
  `fipni revert` en ella (`fipni accept` dice que el archivo ya coincide). La
  comprobación antigua la daba por buena.
- **Una página a la que se le quitó un secreto (`redact`) desde la actualización** no se puede
  recuperar con `revert`: su versión guardada antigua se reescribió. `fipni accept` funciona.

## Cambios interrumpidos

- **Un guardado interrumpido:** usa `accept RUTA` o `revert RUTA`. La versión nueva sin
  terminar se mueve a `conflicts/`. Si la página nunca llegó a crearse, `revert` dice "no
  existe esa página": o `accept RUTA`, o saca el archivo de la carpeta de datos y vuelve a
  iniciar Fipni.
- **Un borrado, una restauración o un traslado interrumpidos:** hay dos sitios implicados: en `pages/`
  y en `trash/` o, en un traslado, la ruta antigua y la nueva dentro de `pages/`. Compáralos, saca el
  equivocado de la carpeta de datos y vuelve a iniciar Fipni. No lo borres hasta estar seguro.

## Base de datos dañada

Fipni arranca igualmente cuando todavía puede leer lo que necesita, y las copias de seguridad
antiguas se conservan hasta que la comprobación vuelva a pasar. Fipni no arregla nada por su
cuenta. La comprobación es `quick_check`, de SQLite: lee el archivo entero, pero no compara los
índices con sus tablas, y no puede saber si un valor bien formado es el correcto.

1. Detén Fipni y copia toda la carpeta de datos a un lugar seguro, en otro disco si puedes.
2. Ejecuta `fipni backup`. **Si se hace,** contiene la base de datos entera, escrita de nuevo, lo
   que arregla un índice dañado. Cámbiale el nombre a la carpeta de datos y restaura esa copia
   ([Restaurar](backups.md#restaurar)). Si al restaurar dice "Comprobación correcta", Fipni
   pudo leerla entera.
3. **Si falla** ("copying the database: ... malformed", o en español "al copiar la base de
   datos: ..."), hay datos que no se pueden leer. Las copias programadas también fallan, y la
   página de estado lo muestra. `fipni backups` muestra las copias anteriores: restaura la más
   nueva que tenga "problemas 0". Al restaurar se vuelve a comprobar la base de datos, lo que
   importa para una copia hecha antes de que Fipni la mirara (antes del 2026-12-20). Lo que cambió después
   de la copia no está en ella, pero los archivos de las páginas siguen en la carpeta a la que
   cambiaste el nombre, en `pages/`.

Restaurar anula todas las claves de los agentes, y los secretos vuelven bloqueados
([backups.md](backups.md#restaurar)).

**Cuando Fipni no arranca** y dice "database disk image is malformed" o "file is not a database",
no puede leer una parte imprescindible (como las páginas, o quién puede entrar). Los pasos son los
mismos; puede que `fipni backup` todavía funcione.

## Base de datos perdida

`fipni reindex` reconstruye el índice de búsqueda. También añade un registro por cada archivo
de página que es idéntico a la copia guardada de su versión, cuando no existe una versión
posterior. Nunca cambia archivos ni registros que ya existan. Se salta una página con un
cambio interrumpido: el cambio sigue anotado, `check` lo sigue informando y la página queda
fuera de la búsqueda hasta que la aceptes con `accept` o la recuperes con `revert` (arriba). Los archivos de los que no se
puede fiar siguen en el informe. Aceptar uno de esos lo convierte en una página **nueva** con
un ID nuevo, así que sus versiones antiguas dejan de estar unidas a ella.

**Restaurar una copia de seguridad suele ser mejor** (consulta [backups.md](backups.md)). Una
base de datos reconstruida recibe un identificador de instalación nuevo, y los agentes, las
claves, las invitaciones y el registro de actividad **no** se pueden reconstruir a partir de
los archivos: cada agente necesitaría una invitación nueva. Los dueños de las páginas están en
los archivos y se conservan.
