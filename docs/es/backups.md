# Copias de seguridad, restauración y exportación

## Qué obtienes

Mientras `fipni serve` está en marcha, hace una copia de seguridad **cada 24 horas** y conserva
las **14** programadas más recientes. La primera se hace en cuanto ha pasado algo (cualquier
cosa en el registro de actividad, `fipni log`: una invitación, una tarea, un secreto, un paquete
de reglas, una página) y toca hacer una copia. Solo se salta una instalación donde aún no ha
pasado nada. Una copia que tocaba mientras Fipni estaba apagado se hace al arrancar de
nuevo. Después de que el ordenador entre en reposo, debería ponerse al día poco después de
despertar (está pensado así, **no se ha probado con un reposo real**).
**No se hacen copias mientras el servidor no está en marcha.** Para que arranque con el
ordenador, ejecútalo como servicio ([own-user.md](own-user.md)).

Las copias van a una carpeta junto a la carpeta de datos, con `-backups` añadido: `~/.fipni`
se copia en `~/.fipni-backups`.

> ⚠️ **Eso está en el mismo disco.** Protege contra errores y contra borrar la carpeta de
> datos, no contra un disco roto o perdido. Pon `backup_dir` en otra unidad, o copia las
> copias a otro sitio: **Descargar el ZIP**, en los [Ajustes](web.md#ajustes) de la página web, envía
> la última a tu navegador, y **Hacer una copia ahora**, allí mismo, hace una nueva. Los dos piden
> la contraseña web.

### Otra unidad, con Fipni como servicio

El archivo del servicio ([own-user.md](own-user.md)) solo deja a Fipni escribir en su propia
carpeta, así que una carpeta de copias en cualquier otro sitio también debe figurar en él, en
la línea `ReadWritePaths=`, **con un `-` delante**:

```ini
ReadWritePaths=/var/lib/fipni -/media/usb/fipni-backups
```

El archivo es `/etc/systemd/system/fipni.service`. Actualizar con `fipni service install` conserva tu línea.
Un Fipni instalado con `--just-me` no tiene ese límite, ni tampoco uno [en un Mac](own-user.md#en-un-mac) o [en Windows](own-user.md#en-windows).

Crea antes la carpeta, solo para el usuario de Fipni, y después recarga y reinicia:

```bash
sudo install -d -o fipni -g fipni -m 700 /media/usb/fipni-backups
sudo systemctl daemon-reload
sudo systemctl restart fipni
```

El `-` importa: sin él, el servicio no arranca en absoluto mientras la unidad no está
conectada. Con él, Fipni arranca y avisa (ver abajo); reinícialo cuando vuelva la unidad. **No
sirve una carpeta bajo `/home`:** el archivo del servicio oculta `/home` (`ProtectHome=yes`), y
nombrar la carpeta no la devuelve. Probado el 2026-12-11 con systemd 259, como servicio de un
usuario con los mismos ajustes, no como servicio del sistema.

**Al arrancar, Fipni prueba la carpeta de copias** cuando las copias programadas están
activadas: crea la carpeta si falta, la lista y escribe en ella un archivo de prueba. Si algo
falla, Fipni arranca igualmente y dice `AVISO: no se pueden hacer copias en la carpeta de copias
...`, y la página de estado muestra en seguida una copia fallida, hasta que se haga una copia
allí.

> ⚠️ **Las copias no están cifradas.** Contienen todas tus páginas, el historial y la
> papelera. En Linux y macOS solo el usuario de Fipni puede leerlas; una copia en otro sitio
> puede no conservar esa protección.

Una copia es un archivo zip con las páginas, todas las versiones antiguas, la papelera,
`conflicts/`, `config.json` y la base de datos, tomados en un mismo momento: los cambios
esperan mientras se hace. **El certificado y su clave no se incluyen.** La base de datos solo
guarda huellas de las claves de los agentes, no las claves. **Los secretos solo están dentro
cifrados, y la clave que los desbloquea (`secrets.key`) nunca se incluye**, así que una copia
copiada no le da a nadie sus valores. Cada archivo se vuelve a leer y se comprueba antes de
que la copia cuente.

## Ajustes (`config.json` en la carpeta de datos)

| Ajuste | Por defecto | Significado |
|---|---|---|
| `backup_every` | `"24h"` | Tiempo entre copias programadas (`"6h"`, `"30m"`; al menos `"1m"`), o `"off"` |
| `backup_keep` | `14` | Copias programadas que se conservan (al menos 1) |
| `backup_dir` | junto a la carpeta de datos | Una ruta completa, fuera de la carpeta de datos |

Los dos primeros los puedes cambiar en los [Ajustes](web.md#ajustes) de la página web, y cuentan al
momento. Reinicia Fipni después de cambiarlos en el archivo. El asistente de configuración pregunta por los
tres y los rellena ([setup.md](setup.md)): `fipni setup apply --backup-every 12h --backup-keep 30`.

## Cuándo se borran las copias antiguas

Solo después de que una copia programada nueva haya pasado su comprobación, y solo copias
**programadas** hechas por **esta instalación**. Estas no se borran nunca:

- las copias que hiciste con `fipni backup`;
- las copias de otra instalación, aunque estén en la misma carpeta. Una carpeta de datos que
  se borró y se empezó de nuevo cuenta como una instalación nueva, así que no puede desplazar
  a las copias antiguas;
- nada, **mientras `fipni check` encuentre un problema**: una copia antigua puede ser la única
  buena. La carpeta crece entonces hasta que se arregle el problema. Una base de datos dañada
  también cuenta: SQLite comprueba la base de datos, y la copia de ella que entra en la copia de
  seguridad, cada vez que se hace una ([problems.md](problems.md#base-de-datos-dañada)).

Las copias manuales y las que quedan de instalaciones antiguas ocupan espacio hasta que las
borres.

La comprobación que hace cada copia pasa a ser la última comprobación de la página de estado.

`check` mira la base de datos, las páginas actuales y sus copias guardadas, **no las versiones
antiguas**. Un daño solo en una versión antigua no impediría que se borraran copias antiguas.

## Comandos

Pon `--data CARPETA` **antes** del archivo o del destino si tus datos no están en `~/.fipni`.

| Comando | Qué hace |
|---|---|
| `fipni backup` | Hace una copia ahora. Funciona con el servidor en marcha. |
| `fipni backups` | Muestra las copias de la carpeta y comprueba cada una. Funciona aunque ya no exista la carpeta de datos. |
| `fipni restore ARCHIVO` | Restaura en una carpeta de datos nueva o vacía |
| `fipni export DESTINO` | Copia las páginas actuales a una carpeta nueva, o a un `.zip`. Detén antes el servidor. |

Una copia programada que falla se anota en el registro del servidor como
`SCHEDULED BACKUP FAILED` y se vuelve a intentar a los 15 minutos. Fipni también guarda, en su
base de datos, el resultado de la última copia (programada o pedida, con el error si falló) y
cuándo se hizo la última buena, para la [página de estado](web.md), que muestra una copia
fallida y la última buena. Antes de cada copia programada Fipni lista la carpeta de copias para
saber si hay que hacer una; cuando incluso eso falla (una carpeta que no puede listar, un disco
que falla), también cuenta como copia fallida, con el error "could not tell whether a backup
is due" (los errores guardados están en inglés). Mírala, o ejecuta `fipni backups`, de vez en
cuando.

## Restaurar

1. Detén Fipni.
2. Busca la copia: `fipni backups --data ~/.fipni`. Si habías puesto `backup_dir` y la carpeta
   de datos ya no existe, mira en esa carpeta: el ajuste se fue con ella.
3. Fipni solo restaura en una carpeta nueva o vacía. Si la carpeta de datos antigua sigue
   existiendo, cámbiale el nombre. Guárdala hasta que estés satisfecho.
4. `fipni restore --data ~/.fipni /ruta/completa/a/fipni-....zip`

**Con Fipni como servicio y con su propio usuario** ([own-user.md](own-user.md)), los mismos pasos
se escriben así, de uno en uno ([en un Mac](own-user.md#en-un-mac), [en Windows](own-user.md#en-windows), con los comandos de ese sistema):

```bash
sudo systemctl stop fipni
sudo -u fipni /usr/local/bin/fipni backups
sudo -u fipni mv /var/lib/fipni/.fipni /var/lib/fipni/.fipni-old
sudo -u fipni /usr/local/bin/fipni restore --data /var/lib/fipni/.fipni /var/lib/fipni/.fipni-backups/FILE.zip
sudo -u fipni /usr/local/bin/fipni secrets recover
sudo systemctl start fipni
```

`FILE.zip` es el nombre de la copia en la lista del segundo comando. Si ya hay una carpeta
`.fipni-old`, de una restauración anterior, usa otro nombre en el tercero. `secrets recover` es solo
para una instalación que guarda secretos: te pide tu clave de recuperación (más abajo).

Se comprueba la copia entera antes de que aparezca nada. Una copia dañada o incompleta se
rechaza y no se crea nada. Después Fipni informa de la misma comprobación que `fipni check`.

**Restaurar anula todas las claves de los agentes y las invitaciones abiertas, cierra
todas las sesiones de la página web** (sus enlaces y las sesiones de los navegadores) **y borra
la contraseña web**, para que no pueda volver un acceso que retiraste. Se conservan los
agentes, los dueños de las páginas y el registro de actividad: ejecuta `fipni invite NOMBRE` de
nuevo para cada agente, `fipni web` para un enlace nuevo, y `fipni web password --user NOMBRE`
para volver a poner la contraseña web. Cada invitación
nueva conserva los permisos que tenía ese agente (la invitación lo dice: "los mismos permisos que
antes"); para dar otros, añade `--rights`. **En el lado del agente, el archivo de la clave antigua
sigue ahí, y esa clave ya no funciona.** Bórralo antes de `fipni connect` o `fipni join`, o da otro
nombre a `--save`: ninguno de los dos escribe encima de un archivo, y los dos lo dicen antes de pedir el código de
invitación, que no se gasta. Si se conectan otros ordenadores, Fipni crea un **certificado nuevo**; dales el
`cert.pem` nuevo, o borra allí el `fipni-cert.pem` antiguo y deja que `fipni connect` descargue el nuevo.

**Los secretos vuelven bloqueados**, porque la copia no tiene clave de desbloqueo.
Desbloquéalos con tu clave de recuperación: `fipni secrets recover`. **Sin la clave de
recuperación se pierden.** Consulta
[secrets.md](secrets.md#copias-de-seguridad-restauración-y-la-clave-de-recuperación).

El texto que tachaste de las páginas con `fipni redact` sigue en las copias hechas antes:
bórralas si importa, conservando al menos una copia buena. También puede estar en las copias de la
base de datos [de antes de actualizar](#volver-a-una-versión-anterior-de-fipni): `fipni redact --yes`
las nombra.

Ejecuta solo una copia de una instalación restaurada. Dos copias comparten el identificador de
instalación; si además comparten carpeta de copias, cada una podría borrar las copias
programadas de la otra.

Si la restauración se interrumpe (un corte de luz), puede quedar junto a la carpeta de datos
una carpeta que termina en `.restoring-...`. Se puede borrar sin problema; después vuelve a
restaurar.

## Exportar

Una exportación sirve para leer tu conocimiento o llevarlo a otro sitio: las páginas actuales
como archivos Markdown en sus carpetas. **No tiene historial, papelera ni base de datos, así
que no es una copia de seguridad.** Usa lo que Fipni guardó, así que los cambios hechos fuera
de Fipni no están.

## Volver a una versión anterior de Fipni

Cuando una versión nueva cambia la base de datos, primero guarda la antigua como
`fipni.db.before-upgrade-from-N` en la carpeta de datos. Qué vuelta atrás elegir depende de lo que
se hizo desde la actualización. Lee `fipni log` antes de detener el Fipni nuevo: lo muestra
(`--limit 500` para ver más líneas), y es también tu lista de lo que habrá que hacer otra vez.

- **No se editó ninguna página desde entonces** (lo normal, cuando vuelves atrás pronto): usa la
  base de datos guardada. Detén Fipni, copia toda la carpeta de datos a un sitio seguro, saca de la
  carpeta de datos `fipni.db`, `fipni.db-wal` y `fipni.db-shm` (los que existan), copia el archivo
  guardado como `fipni.db`, mira qué ha vuelto ([más abajo](#lo-que-vuelve-sin-avisar)) y arranca el
  Fipni anterior.
- **Se editaron páginas desde entonces** (todo lo que guardó una versión nueva: un texto, un título o
  unas etiquetas nuevas, un enlace arreglado tras mover una página, `fipni undo`, `accept`,
  `redact` o `transfer-owner`), **o no estás seguro:** restaura la copia de seguridad hecha justo antes de
  actualizar, con el Fipni anterior ([Restaurar](#restaurar)). Cancela todas las claves de agente, y
  los secretos necesitan tu clave de recuperación. Con la base de datos guardada y un Fipni anterior
  al 2026-12-20, el día del primero público, una página editada se quedaría atascada: `fipni accept` la rechaza ("ya existe con otro
  contenido"), y después de `fipni revert` no sale adelante ningún cambio posterior en ella. Desde
  entonces, `fipni accept` y `fipni revert` arreglan esa página
  ([problems.md](problems.md#después-de-volver-a-un-fipni-anterior)). Una copia de seguridad hecha
  después de la actualización no sirve aquí: el Fipni anterior la rechaza. **Cuando el Fipni
  anterior es del 2026-12-20 o posterior,** la base de datos guardada sirve también con páginas editadas: antes
  de arrancarlo, ejecuta `fipni check` con él y luego arregla cada página editada que nombre con
  `fipni accept` o `fipni revert` ([problems.md](problems.md#después-de-volver-a-un-fipni-anterior)
  dice cuál).

**Un Fipni anterior puede perder lo que no conoce, sin decir nada.** Uno anterior al 2026-12-20 lee una página cuyas fuentes tienen
[citas](knowledge.md#fuentes), pero cuando vuelve a guardar esa página, por lo que sea, las citas desaparecen de ella. Siguen en la versión
anterior de la página. Las citas no cambiaron nada en la base de datos, así que nada impide arrancar ese Fipni anterior con los mismos datos: usa la copia de
seguridad hecha justo antes de actualizar, o vuelve a mirar esas páginas más tarde.

De las dos formas, todo lo hecho desde la actualización desaparece de Fipni. Los archivos de las
páginas, tal como estaban, siguen en la copia que hiciste de la carpeta de datos, o en la que
cambiaste de nombre para restaurar.

**Fipni nunca sustituye ni borra una copia guardada.** Borrar una es cosa tuya: pierdes esa vuelta
atrás, y con ella el texto que contenga y que hayas
[tachado](secrets.md#tachar-un-secreto-del-historial-de-una-página) después en tus páginas. Si ya hay un archivo con ese nombre, de una
actualización anterior, no se hace una copia nueva, y volver atrás desde la antigua perdería
también todo lo cambiado desde entonces. Pasa, por ejemplo, si volviste atrás una vez y ahora
actualizas de nuevo.

Cada arranque nombra las copias guardadas en la carpeta de datos, con la fecha de cada archivo,
antes de la línea "Fipni está funcionando". **Si una actualización encontró una copia más antigua
y por eso no hizo una nueva, lo dice con un AVISO,** una sola vez: en ese arranque, o en el
comando que hizo la actualización (`fipni check`, `reindex`, `accept`, `revert` o
`transfer-owner --yes`, cuando uno de
ellos es el primero en abrir la carpeta de datos). Así que lee esas líneas después de actualizar
y comprueba que la copia tiene la fecha de la actualización. Si no la tiene, vuelve atrás con la
copia de seguridad hecha justo antes de actualizar ([Restaurar](#restaurar); una restauración
cancela todas las claves de agente). Una actualización que se paró a medias y se intentó de nuevo
también avisa: su copia es entonces del primer intento, de unos minutos antes, y es buena.

Para que la próxima actualización haga una copia nueva, saca antes la antigua de la carpeta de
datos.

### Lo que vuelve sin avisar

La base de datos guardada conoce Fipni como estaba al actualizar. La comprobación compara con ella
los archivos de las páginas, así que una página creada, movida o enviada a la papelera desde
entonces aparece como un problema ([problems.md](problems.md)). **Todo lo demás queda como estaba al
actualizar, y nada te lo dice:**

| Qué | Después de volver atrás |
|---|---|
| Claves y permisos de los agentes | Una clave que retiraste o sustituiste desde entonces vuelve a funcionar, con sus permisos de antes. Un agente que se unió desde entonces, o que recibió una clave nueva, no tiene acceso |
| Invitaciones | Una que estaba abierta al actualizar se puede usar hasta que caduque, aunque la cancelaras después |
| El interruptor de emergencia y las pausas | Desactivados, si Fipni se detuvo, o un agente quedó en pausa, solo después de actualizar |
| Solicitudes de aprobación | Una que rechazaste desde entonces vuelve a esperar. Una aprobada antes de actualizar se puede aplicar hasta que caduque |
| Secretos | Los valores antiguos, y la lista antigua de quién puede leer cada uno. Uno borrado desde entonces ha vuelto; uno guardado desde entonces ya no está |
| Tareas, paquetes de reglas, plantillas | Como estaban |
| Carpetas compartidas | Como estaban: una que dejaste de compartir desde entonces vuelve a estar compartida. Un Fipni anterior a `fipni share` no conoce ninguna |
| Acceso automático a los secretos nuevos | Como estaba: un agente al que se lo quitaste desde entonces vuelve a tenerlo. Un Fipni anterior a `fipni secrets auto-grant` no conoce ninguno |
| El registro de actividad | Termina en la actualización, así que tampoco muestra nada de esto |

**Así que mira antes de arrancar el Fipni anterior:** los agentes entran en cuanto funciona, y estos
comandos, ejecutados con el programa anterior, funcionan con el servidor detenido. Si necesitas
tiempo, `fipni stop` deja antes fuera a todos los agentes hasta `fipni resume`.

- `fipni agents`: ejecuta otra vez `fipni revoke NOMBRE` para cada agente que no deba tener acceso
  (cancela también una invitación abierta), y `fipni invite --replace --rights LISTA NOMBRE` para cada
  uno que necesite una clave nueva. **Pon tú los permisos:** con un Fipni anterior al 2026-12-20, una invitación sin
  `--rights` es para todos los permisos, también después de una restauración. La primera línea dice
  si Fipni está detenido, y la línea de un agente en pausa dice "EN PAUSA".
- `fipni approvals`: `fipni deny NÚMERO` para cada solicitud que no quieras. Una ya aprobada no se
  puede rechazar; la lista dice hasta cuándo se puede aplicar.
- `fipni secrets`: quién puede leer cada uno, y qué agentes pueden leer cada secreto nuevo. Otra vez
  `fipni secrets ungrant`, `fipni secrets auto-ungrant` y `fipni secrets remove` donde haga falta. Un valor que se cambió desde entonces hay que cambiarlo de nuevo.
- `fipni todos` y `fipni rules`: qué está abierto, y qué paquetes están activados.
- `fipni share`: qué carpetas están compartidas, y con quién, si ese Fipni tiene el comando.

Después de restaurar una copia de seguridad vale la misma lista, salvo las claves, las invitaciones
y las solicitudes de aprobación: una restauración las cancela todas.

Se probó el 2026-12-14, antes de que Fipni fuera público, de una versión a la anterior, de las dos formas, con un cambio de cada
tipo hecho después de actualizar; y otra vez con la versión que arregla las páginas editadas.
