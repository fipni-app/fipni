# El icono en la esquina de la pantalla

`fipni-tray` es un programa pequeño que muestra un icono, una llavecita, junto al reloj. Dice si Fipni está en marcha, abre la página web, y enciende y apaga
Fipni con un clic. No lo necesitas: `fipni service` hace lo mismo en una terminal.

Es para Linux y Windows. En un Mac todavía no hay icono. Está junto a `fipni` en [lo que descargaste](install.md).

## Iniciarlo

**En Linux,** haz doble clic en `fipni-tray` en esa carpeta, o escribe allí:

```bash
./fipni-tray &
```

Después puedes cerrar la terminal. El icono se queda.

**En Windows,** haz doble clic en `fipni-tray.exe` en esa carpeta. Windows pone los iconos nuevos detrás de `^`, junto al reloj. Arrástralo desde ahí
a la barra de tareas si quieres verlo siempre.

Es el icono del Fipni de este ordenador. Inícialo como tú mismo, sin `sudo` y no como administrador.

## Qué dice el icono

| El icono | Qué significa |
|---|---|
| en color | Fipni está en marcha |
| gris, con una línea que lo cruza | Fipni está apagado, o no está instalado como servicio. El menú dice cuál de las dos |
| gris, con un "!" | Fipni se detuvo solo, con un error. El menú tiene el comando que muestra por qué |

Pregunta cómo está Fipni cada diez segundos, y cuando abres el menú. No salta ningún mensaje.

## El menú

- **Abrir la página web** abre [la página para personas](web.md) en tu navegador. Allí inicias sesión como siempre: el icono no sabe ninguna contraseña.
- **Abrir en ventana propia** abre la página web en una ventana limpia independiente (modo `--app` de Microsoft Edge o Google Chrome, sin barra de direcciones ni pestañas), o en tu navegador predeterminado si ninguno está instalado.
- **Apagar Fipni** lo detiene hasta que lo enciendas otra vez, o hasta que el ordenador arranque la próxima vez. Con [la manera sencilla](own-user.md#la-manera-sencilla-como-tú),
  hasta que inicies sesión la próxima vez. En ese tiempo los agentes no reciben respuesta, y no se pierde nada. Para dejar
  fuera solo a los agentes, con la página web en marcha, está `fipni stop`: les rechaza todo, también leer.
- **Arrancar cuando inicio sesión** hace que el icono venga solo. Al principio está desactivado. Con la marca, una copia del programa va a tus propios programas: en Linux a
  `~/.local/bin`, en Windows a `%LOCALAPPDATA%\Programs\Fipni`. Así puedes borrar la carpeta de la descarga.
- **Cerrar este icono** cierra solo el icono. Fipni sigue en marcha.

Iniciar `fipni-tray --open` (usado por el acceso directo del Menú Inicio en Windows) también abre la página web en cuanto encuentra Fipni en marcha — o al instante si el icono ya estaba abierto.

Un Fipni que iniciaste a mano con `fipni serve`, o en Docker, se muestra cuando está en la dirección de siempre, `127.0.0.1:8765`. No se puede apagar
desde aquí. Si Fipni también está instalado como servicio, y ese está apagado, tampoco se puede abrir la página web desde aquí: el icono no puede
saber quién contesta en su lugar, y tú escribirías allí tu contraseña.

## Por qué pide tu contraseña

Cuando Fipni funciona [con su propio usuario](own-user.md), solo el administrador puede encenderlo o apagarlo. Por eso tu sistema te pregunta en su propia ventana: Linux te pide
la contraseña, Windows si estás de acuerdo. Pregunta cada vez. El icono nunca ve la contraseña, y lo que permites es un solo comando, `fipni service restart` o
`fipni service stop`. Con la manera sencilla no se pregunta nada.

**Di que sí solo cuando acabas de hacer clic.** El icono es un programa tuyo, y un agente que puede ejecutar comandos como tú puede hacer con él lo mismo que tú,
o mostrar una ventana que parece igual. Cuando una ventana pida tu contraseña y no has hecho clic, ciérrala.

El icono no tiene ninguna clave de Fipni. No puede aprobar nada, ni leer o cambiar una página.

## Cuando no enciende ni apaga Fipni

- **"Tu sistema no ha dado los permisos de administrador", en Linux:** la contraseña no era correcta, o la tuya no vale aquí para eso, o no hay ventana
  que la pida, como en algunos escritorios pequeños. Tu sistema no le dice al icono cuál de ellas es. El menú muestra el comando que hay que escribir.
- **"Alguien que no es el administrador puede cambiar …":** lo que permites se ejecuta con los permisos de administrador. Por eso el programa instalado
  tiene que ser uno que nadie más pueda cambiar por otro, y el icono lo mira cada vez, antes de preguntarte. El menú nombra el archivo o la carpeta. No
  ejecutes tampoco ese programa con `sudo`. En Linux, `ls -ld` y el nombre muestran de quién es. Devuélveselo al administrador, una carpeta con
  `sudo chown root:root CARPETA` y `sudo chmod go-w CARPETA`, y después [instala Fipni otra vez](own-user.md) desde una descarga tuya de la que te fíes.

## Cuando no hay icono

- **GNOME** no tiene por sí solo sitio para iconos así, y el programa lo dice. La extensión "AppIndicator and KStatusNotifierItem Support" lo añade; Ubuntu ya la
  tiene. KDE, Xfce y Cinnamon no necesitan nada. Eso es lo que escriben otros: no los hemos probado uno por uno.
- **"Aquí no hay ningún escritorio":** este ordenador no tiene, o has entrado por la red, como con SSH. `fipni service` hace lo mismo en una terminal.
- **"El icono ya está ahí":** solo hay uno. En Windows, mira detrás de `^`.
- **"El icono se inició como administrador", en Windows:** ejecuta otros programas tuyos, y esos tendrían los permisos de administrador sin ninguna
  pregunta. Cierra esa ventana e inícialo con un doble clic. Una cuenta que siempre es el administrador no tiene otra manera, y ahí arranca.

En Windows, una ventana pequeña dice estas cosas después de un doble clic.

**Probado a mano en un PC normal** con Windows 11 Home (2026-12-24, v0.1.0-rc.2): el icono junto al reloj, su menú, abrir la página web, apagar y encender Fipni
con la pregunta de Windows, y dos de estas ventanas pequeñas. **Nadie ha probado allí todavía:** "Arrancar cuando inicio sesión", ni el icono de un Fipni
instalado con `--just-me`.

## Actualizarlo, y deshacerse de él

**Para actualizarlo,** cierra el icono e inicia el de la descarga nueva. Con la marca para el inicio de sesión, ocupa por sí solo el lugar de la copia anterior.

**Para deshacerte de él,** quita la marca y cierra el icono. Después borra la copia, si la hay: `~/.local/bin/fipni-tray`, o en Windows
`%LOCALAPPDATA%\Programs\Fipni\fipni-tray.exe`. Fipni no lo necesita.

## Desde el código fuente

```bash
CGO_ENABLED=0 go build -o fipni-tray ./cmd/fipni-tray
```

En Windows van además `-ldflags "-H=windowsgui"` y un nombre que termine en `.exe`. Sin lo primero, una ventana negra se queda abierta junto al icono.
