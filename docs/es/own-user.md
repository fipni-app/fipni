# Ejecutar Fipni con su propio usuario

Las aprobaciones, el interruptor de emergencia y deshacer solo son reales si los agentes no
pueden hacer lo que hace una persona. **Un agente que puede ejecutar comandos como el usuario
con el que funciona Fipni puede aprobar sus propios cambios, desactivar el interruptor de
emergencia o editar directamente los datos de Fipni.** Así que en un ordenador donde los agentes
ejecutan comandos, Fipni debe funcionar con un usuario propio, y los comandos de la persona
deben necesitar una contraseña que los agentes no tengan.

Esta guía es para **Linux con systemd** (Fedora, Debian, Ubuntu y la mayoría de los demás), para
**macOS** y para **Windows**. Los comandos que muestra son los de Linux; [En un Mac](#en-un-mac) y [En Windows](#en-windows) dicen qué escribir ahí.
Usa `sudo`, así que necesita la contraseña del administrador. Cada paso dice cómo se ve que ha
funcionado. Donde ningún agente ejecuta comandos, hay una [manera más sencilla](#la-manera-sencilla-como-tú),
sin ninguna de las dos cosas.

## Qué protege qué

| | Quién puede hacerlo |
|---|---|
| Leer o cambiar los datos, las claves y los ajustes de Fipni | solo el usuario `fipni` (su carpeta está cerrada para todos los demás) |
| Aprobar, rechazar, detener, reanudar, deshacer, cambiar de dueño las páginas de un agente (`fipni transfer-owner`), compartir una carpeta (`fipni share on`, `off`), invitar, revocar, tachar, todos los comandos `fipni secrets`, `fipni run`, y cambiar los paquetes de reglas (`fipni rules on`, `off`, `set`, `remove`) | solo quien puede convertirse en `fipni`: con `sudo` y la contraseña |
| Reanudar agentes, cambiar ajustes, hacer o descargar una copia de seguridad y cambiar la contraseña web en la [página web](web.md) | quien tiene allí la sesión abierta y vuelve a escribir la contraseña web. Unos pocos ajustes de cada día, Descartar y Probar la conexión con la IA solo necesitan la sesión |
| Desbloquear los secretos | Fipni, con `secrets.key`, que solo puede leer el usuario `fipni`; o tú, con la clave de recuperación que guardas en otro sitio |
| Sustituir el programa Fipni | solo el administrador (está en `/usr/local/bin`; en un Mac, en `/Library/Fipni`, en Windows en `C:\Program Files\Fipni`) |
| Leer páginas y proponer cambios | los agentes, con sus claves, según las reglas |

**Para que esto se sostenga, los agentes no deben tener permisos de administrador:** ni la
contraseña de `sudo`, ni una regla que les deje usar `sudo` sin ella, ni pertenecer a grupos
que equivalgan a lo mismo, como `docker`. Compruébalo con `id` como el usuario con el que
funcionan los agentes. **Tampoco deben llegar a saber la contraseña web:** con ella podrían aflojar los
ajustes que los frenan. Guárdala en un gestor de contraseñas que pregunte antes de darla, no en un
archivo.

## 1. Instala

En la carpeta de un Fipni [ya hecho](install.md) que has desempaquetado, o en la que tiene su código fuente. La primera línea lo compila desde el código
fuente: con uno ya hecho, no la escribas.

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
sudo ./fipni service install
```

Si ha funcionado: `Fipni está en marcha. Acepta conexiones en 127.0.0.1:8765.`, y `Arranca con el
ordenador.` El comando dice cada cosa que hace:

- crea el usuario `fipni`, que no puede iniciar sesión ni tiene `sudo`, y la carpeta `/var/lib/fipni`,
  cerrada para todos los demás. Los datos de Fipni estarán en `/var/lib/fipni/.fipni`, y sus copias de
  seguridad en `/var/lib/fipni/.fipni-backups`;
- pone el programa en `/usr/local/bin/fipni`, donde solo el administrador puede cambiarlo;
- escribe el [archivo de servicio](../../internal/service/fipni.service), que le dice al sistema que inicie
  Fipni como `fipni` y que solo le deje escribir en su propia carpeta;
- inicia Fipni, y espera hasta que acepta conexiones.

**Primero mira, y no cambia nada si algo estorba:** otro programa en la dirección de Fipni, un usuario
o una carpeta con ese nombre que no son de Fipni, o ajustes con un error. Si Fipni se inicia y se vuelve
a detener, muestra los últimos mensajes del propio Fipni. Cuando lo hayas arreglado, escribe otra vez el
mismo comando: sigue desde donde estaba.

Fipni habla el idioma de tu sistema. Para elegir otro: `sudo env FIPNI_LANG=es ./fipni service install`.

En cualquier momento después:

```bash
/usr/local/bin/fipni service status
```

Dice si Fipni está en marcha y si arranca solo. Fipni también vuelve a arrancar solo si se detiene por
un error, por ejemplo cuando la dirección de Tailscale aún no está activa. Sus mensajes:
`sudo journalctl -u fipni` (añade `-f` para seguirlos). Sin `sudo`, algunos sistemas, como Debian, no te
muestran ninguno.

**No debe haber ninguna línea `AVISO: las aprobaciones no están protegidas`** (en inglés, `WARNING:
approvals are not protected`), ni en esos mensajes ni de `service install`, `service status` o `service restart`. Si la hay, alguien que no es el
administrador puede cambiar el archivo del programa, o una carpeta del camino hasta él. La línea dice
cuál: devuelve esa carpeta al administrador.

## 2. Ajustes

Fipni ya funciona con ajustes seguros: solo se llega a él desde este ordenador, y hace una copia de
seguridad cada día. Para cambiarlos, usa el asistente de configuración ([setup.md](setup.md)), ejecutado
como `fipni`: un agente puede llevar la charla, y tú ejecutas los comandos que te dé:

```bash
sudo -u fipni /usr/local/bin/fipni setup questions
sudo -u fipni /usr/local/bin/fipni setup apply --backup-every 12h
sudo /usr/local/bin/fipni service restart
```

Si ha funcionado: `Guardado en /var/lib/fipni/.fipni/config.json` (en inglés, `Saved in`), con cada
cambio en una lista, y después del último, `Fipni está en marcha`. Para verlo en español con `sudo`:
[setup.md](setup.md). Si todas las respuestas son ya las que Fipni usa por defecto
(`--backup-every 24h`, por ejemplo) y aún no hay `config.json`, el segundo dice `Nada que escribir`
(en inglés, `Nothing to write`), con los pasos siguientes. No pasa nada: Fipni usa esos valores.

`service restart` lee los ajustes antes de detener nada. Si tienen un error, lo dice, y el Fipni que
está en marcha sigue. Como administrador solo los lee de un archivo normal: rechaza un `config.json` que
sea un enlace, y un enlace en el lugar de la carpeta de datos que lleve fuera de `/var/lib/fipni`.
`service install` rechaza un enlace en el lugar de la propia `/var/lib/fipni`. Para tener los datos en otra
unidad, monta la unidad ahí.

**El idioma** no está en `config.json`. Para un Fipni que ya está instalado, es la línea
`Environment=FIPNI_LANG=en` de su archivo de servicio: `sudoedit /etc/systemd/system/fipni.service`, pon
`es`, y después `sudo systemctl daemon-reload` y `service restart`, como arriba.

O, si ya tienes un `config.json` (por ejemplo, con `network_listen`), cópialo y reinicia:

```bash
sudo install -o fipni -g fipni -m 0600 config.json /var/lib/fipni/.fipni/config.json
sudo /usr/local/bin/fipni service restart
```

## 3. Mover una instalación que ya existe

Para seguir con las páginas de un Fipni que ejecutabas de otra manera, detén ese, y pon toda su carpeta
de datos en el lugar de la nueva, que está vacía. `OLD-DATA-FOLDER` es la carpeta de datos del antiguo. De uno en uno:

```bash
sudo systemctl stop fipni
sudo mv /var/lib/fipni/.fipni /var/lib/fipni/.fipni-empty
sudo cp -a OLD-DATA-FOLDER /var/lib/fipni/.fipni
sudo chown -R fipni:fipni /var/lib/fipni/.fipni
sudo mv /var/lib/fipni/.fipni/tls /var/lib/fipni/tls-old
sudo /usr/local/bin/fipni service restart
```

El quinto es para una instalación que usan otros ordenadores, y en cualquier otra falla sin hacer daño.
Hace que Fipni **cree un certificado de red nuevo**, porque los agentes pueden haber leído la clave
privada antigua: da a cada uno de los otros ordenadores el `cert.pem` nuevo. Borra la carpeta de datos
antigua cuando todo vaya bien, para que nadie la use por error.

Si el antiguo estaba instalado [como tú](#la-manera-sencilla-como-tú), ejecuta primero
`~/.local/bin/fipni service uninstall`, antes del paso 1. Conserva los datos, en `~/.fipni`.

## 4. Los comandos de la persona

Todos los comandos que cambian Fipni se ejecutan como `fipni`, con la ruta completa:

```bash
sudo -u fipni /usr/local/bin/fipni approvals
sudo -u fipni /usr/local/bin/fipni show 12
sudo -u fipni /usr/local/bin/fipni approve 12
sudo -u fipni /usr/local/bin/fipni stop
sudo -u fipni /usr/local/bin/fipni invite bot-name
sudo -u fipni /usr/local/bin/fipni secrets init
```

Para la página web, elige primero su contraseña, y solo después abre un enlace de `fipni web`:
mientras no hay contraseña, un navegador que entró con un enlace no la necesita durante 10 minutos
([web.md](web.md#la-primera-configuración)).

```bash
sudo -u fipni /usr/local/bin/fipni web password --user admin
```

Secretos ([secrets.md](secrets.md)): la clave de desbloqueo es
`/var/lib/fipni/.fipni/secrets.key`, que solo puede leer `fipni`. Guarda la clave de recuperación
que muestra `secrets init` **fuera de este ordenador**: tu propia cuenta es donde funcionan los
agentes. `fipni run` inicia su programa como `fipni`, no como tú. Por eso solo entrega los
secretos que hayas permitido por su nombre (`fipni secrets allow-run NAME`), y solo inicia un
programa que tu propia cuenta, donde funcionan los agentes, no pueda cambiar: no un script de
tu carpeta personal ([secrets.md](secrets.md#tus-propios-comandos)).

`sudo` te pide tu contraseña. Ejecutar `fipni` como administrador (`sudo fipni ...`) se rechaza a
propósito: los archivos que creara pertenecerían al administrador, y Fipni ya no podría
abrirlos. La única excepción es `fipni service`, que no crea nada en la carpeta de datos.

## 5. Comprueba que la protección es real

Ejecuta esto **como el usuario con el que funcionan los agentes** (normalmente el tuyo):

| Comando | Si ha funcionado |
|---|---|
| `ls /var/lib/fipni` | `Permission denied` o `Permiso denegado` |
| `/usr/local/bin/fipni approvals --data /var/lib/fipni/.fipni` | un rechazo (permiso denegado) |
| `sudo -k; sudo -n -u fipni /usr/local/bin/fipni approvals` | `a password is required` |
| `sudo -u fipni printenv HOME` (pide la contraseña) | `/var/lib/fipni` |
| `id` | ningún grupo `docker`, `libvirt` o parecido (`sudo` o `wheel` valen, siempre que la tercera línea pida la contraseña) |

La cuarta línea comprueba que `sudo -u fipni` encuentra la carpeta de datos de Fipni sin
`--data`. Si muestra otra cosa, añade `--data /var/lib/fipni/.fipni` a cada comando.

## Actualizar

**Primero guarda una vuelta atrás**, mientras la versión antigua sigue funcionando:

```bash
cp /usr/local/bin/fipni ~/fipni-before-upgrade
sudo -u fipni /usr/local/bin/fipni backup
sudo ls -l /var/lib/fipni/.fipni/
```

El primero guarda el programa que tienes ahora (cualquiera puede copiarlo, así que no necesita
`sudo`); el segundo hace una copia de seguridad ("Copia de seguridad hecha y comprobada: ...");
el tercero lista la carpeta de datos: fíjate en los archivos
`fipni.db.before-upgrade-from-N` que ya están.

Después, con el [programa ya hecho](install.md) más nuevo (sin la primera línea) o con el código fuente más nuevo, los mismos dos comandos del paso 1:

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
sudo ./fipni service install
```

Pone el programa más nuevo en su sitio, reinicia Fipni y espera hasta que acepta conexiones. Los datos y
los ajustes se quedan, y también el archivo de servicio: si el tuyo no es el que escribe este Fipni, lo
dice y lo deja como está. Si el programa es el mismo, no se cambia nada.

Fipni copia su base de datos antes de actualizarla. Si la versión
nueva cambia la base de datos, la misma lista muestra un `fipni.db.before-upgrade-from-N` nuevo,
con la fecha del reinicio: esa copia (o la copia de seguridad, si se editaron páginas desde
entonces) y el programa que guardaste son la vuelta atrás
([backups.md](backups.md#volver-a-una-versión-anterior-de-fipni)). El arranque también nombra estas
copias con sus fechas (`sudo journalctl -u fipni -n 30`), y muestra un AVISO si una copia más antigua
estaba en medio y no se hizo una nueva.

**Una base de datos grande puede tardar más de un minuto.** Entonces el comando dice que Fipni aún no
acepta conexiones. Hasta que lo haga, los comandos que abren ellos mismos la base de datos (como
`fipni todos`, `fipni rules` o `fipni invite`) se niegan con "primero hay que actualizar la base
de datos". No pasa nada: no cambiaron nada. Espera a que `sudo journalctl -u fipni -n 20` muestre que
Fipni está funcionando, y vuelve a ejecutar el comando.

**Una instalación hecha a mano,** con una versión anterior de esta guía, tiene el mismo usuario y los
mismos sitios, así que los mismos dos comandos también la actualizan. Dicen que su archivo de servicio es
distinto: le falta la línea `TimeoutStopSec=75s`, que da tiempo a Fipni para terminar lo que está
haciendo. Para tener el archivo nuevo, aparta el tuyo (`sudo mv /etc/systemd/system/fipni.service ~/`),
instala otra vez, y vuelve a poner tus propias líneas.

## Apagarlo por un rato

```bash
sudo /usr/local/bin/fipni service stop
```

Si todo va bien: `Fipni está apagado.` Los agentes y la página web no reciben respuesta, y no se pierde nada. **Vuelve cuando el
ordenador arranca otra vez,** o cuando escribes `sudo /usr/local/bin/fipni service restart`. En una instalación [como tú mismo](#la-manera-sencilla-como-tú), sin
`sudo`, vuelve la próxima vez que inicies sesión. [El icono](tray.md) hace lo mismo con un clic.

Para dejar fuera solo a los agentes está `fipni stop`, [el interruptor de emergencia](safety.md#cuando-algo-va-mal-el-interruptor-de-emergencia): les
rechaza todo, también leer, hasta que los dejes volver. La página web sigue en marcha para ti.

En Windows, un Fipni que acaba de detenerse por un error no se puede apagar por un rato, porque Windows está a punto de arrancarlo
otra vez. El comando lo dice. `service restart` muestra qué falla.

## Detenerlo para siempre

```bash
sudo /usr/local/bin/fipni service uninstall
```

Si ha funcionado: `Fipni está detenido y ya no arranca solo.` **Solo se quita el servicio.** Las páginas,
los ajustes, las claves y las copias de seguridad se quedan en `/var/lib/fipni`, y también el programa y
el usuario `fipni`, para que aún puedas consultarlas, o [exportar](backups.md) las páginas. Si el archivo
de servicio tenía líneas tuyas, se guarda como `fipni.service.old`. El comando muestra cómo seguir más
adelante, y cómo borrar también lo demás, que no se puede deshacer.

## La manera sencilla: como tú

En un ordenador donde **ningún agente ejecuta comandos**, Fipni puede funcionar como tú, sin `sudo`:

```bash
./fipni service install --just-me
```

Pone el programa en `~/.local/bin/fipni` y guarda los datos en `~/.fipni` (`--data CARPETA` elige otro
sitio). Entonces Fipni arranca cuando inicias sesión y se detiene cuando la cierras. `status`, `restart`,
`uninstall` y una actualización (`./fipni service install`) funcionan como arriba, todo sin `sudo`, y
escribes los comandos de la persona sin `sudo -u fipni`.

> ⚠️ **Así las aprobaciones no están protegidas.** Todo lo que se ejecuta como tú, también los agentes,
> puede hacer todo lo de la tabla del principio: aprobar sus propios cambios, desactivar el interruptor de
> emergencia, leer todos los secretos. El comando lo dice cada vez, y también `service status`.

Para que funcione desde que arranca el ordenador, con la sesión iniciada o no: `loginctl enable-linger`.
Es un ajuste para todos tus propios servicios, no solo para Fipni, así que Fipni te lo deja a ti.

[En un Mac](#en-un-mac) y [en Windows](#como-tú-en-windows) hay algunas diferencias.

## En un Mac

`fipni service` también funciona ahí, con `launchd`, el programa del propio Mac para iniciar servicios. Vale
todo lo de arriba, y los dos comandos del paso 1 son los mismos. Los sitios y unos pocos comandos, no.
**Donde una guía muestra lo de la izquierda, escribe lo de la derecha:**

| En Linux | En un Mac |
|---|---|
| `sudo -u fipni /usr/local/bin/fipni ...` | `sudo -H -u fipni /Library/Fipni/fipni ...` |
| `sudo /usr/local/bin/fipni service ...` | `sudo /Library/Fipni/fipni service ...` |
| `/var/lib/fipni` | `/Library/Fipni/home` |
| `sudo journalctl -u fipni` | `sudo tail -n 50 /Library/Fipni/fipni.log` (añade `-f` para seguirlos) |
| `/etc/systemd/system/fipni.service` | `/Library/LaunchDaemons/io.github.fipni-app.fipni.plist` |
| `sudoedit -u fipni FILE` | `sudo -H -u fipni nano FILE` |
| `sudo systemctl stop fipni` | `sudo launchctl bootout system/io.github.fipni-app.fipni` |
| `sudo systemctl start fipni` | `sudo /Library/Fipni/fipni service restart` |
| `sudo systemctl daemon-reload` | nada: `service restart` vuelve a leer el archivo de servicio |

**Después de `sudo launchctl bootout`, mira antes de mover o recuperar `.fipni`.** Puede responder mientras Fipni
aún termina una petición, que puede tardar un minuto. Espera a que `/Library/Fipni/fipni service status` diga
`NO está en marcha`.

**No te dejes `-H`.** Le da al comando la carpeta personal del usuario de Fipni. Sin él, `sudo` en un Mac
conserva la tuya, y Fipni busca sus datos en el sitio equivocado. En el paso 5 es `sudo -H -u fipni printenv
HOME`, y la respuesta es `/Library/Fipni/home`.

- **Por qué `/Library/Fipni`:** en un Mac con procesador Intel, Homebrew hace tuya la carpeta `/usr/local/bin`, así
  que todo lo que se ejecuta como tú podría poner allí otro programa. Por la misma razón, no guardes allí un
  programa que deba iniciar `fipni run`. En el paso 5, `id` puede mostrar el grupo `admin`: vale, siempre que la
  tercera línea pida la contraseña.
- **El idioma** es la palabra que hay debajo de `FIPNI_LANG` en el
  [archivo de servicio](../../internal/service/fipni.plist): `sudo nano
  /Library/LaunchDaemons/io.github.fipni-app.fipni.plist`, cambia `en` por `es`, y después `service restart`. Si el
  archivo tiene un error, el comando lo dice, y el Fipni que está en marcha sigue.
- **Los mensajes** van a un archivo, porque un Mac no guarda ninguno por sí mismo. Solo pueden leerlo el usuario de
  Fipni y el administrador, y Fipni lo vacía cuando pasa de un megabyte.
- **Una dirección en uso.** Un Mac dice que una dirección está en uso hasta medio minuto después de que se detenga ahí
  el programa de otro usuario. Por eso el primer inicio puede tardar ese tiempo, justo después de detener un Fipni tuyo:
  lo sigue intentando durante 40 segundos, y sus mensajes lo dicen. `service install --just-me` no espera: vuelve a
  escribirlo medio minuto después.
- **Fipni está menos encerrado.** En Linux, su archivo de servicio solo le deja escribir en su propia carpeta. En un
  Mac también puede escribir donde puede cualquier usuario, como `/tmp`. Lo que los agentes pueden hacerle a Fipni
  es lo mismo en los dos.
- **Las copias de seguridad en otra unidad** no necesitan ninguna línea en el archivo de servicio, solo una carpeta en
  la que pueda escribir el usuario de Fipni. Pero macOS puede no dejar que un servicio llegue a una unidad que se
  puede quitar. No lo hemos probado: mira la página de estado después de reiniciar.
- **macOS puede avisarte de que se ha añadido algo que funciona en segundo plano,** y lo muestra en Ajustes del
  Sistema, en los ítems de inicio. Déjalo activado ahí, o el Mac no inicia Fipni.
- **Como tú** (`--just-me`): Fipni arranca cuando inicias sesión en la pantalla del Mac, y una sesión por la red no
  cuenta. Un Mac no tiene nada como `enable-linger`. El archivo de servicio está en `~/Library/LaunchAgents`, y los
  mensajes, en `~/Library/Logs/fipni.log`. Con `--data`, no elijas una carpeta de Escritorio, Documentos, Descargas ni
  iCloud Drive: macOS pregunta antes de que un programa pueda leerlas, y a un servicio se lo puede negar.
- **Después de `service uninstall`,** un archivo de servicio con líneas tuyas se guarda en `/Library/Fipni`, con `.old`
  al final de su nombre. Los comandos que borran lo demás son los del propio Mac, y el comando los muestra. Si el que
  borra el usuario responde `-14120`, inicia sesión en la pantalla del Mac y escríbelo ahí: si no, un Mac puede negarse.

GitHub instala, actualiza y quita Fipni de las dos maneras en un Mac de verdad con Apple silicon una vez por semana, a mano, y para la etiqueta de una versión. En uno con procesador Intel lo instala, lo inicia y lo quita con su propio usuario. Nadie ha apagado todavía un Mac para volver a encenderlo.

## En Windows

`fipni service` también funciona ahí, como un servicio de Windows con un usuario propio, que se llama `NT SERVICE\fipni`. Todo lo
anterior vale; `--just-me` tiene [su propia parte más abajo](#como-tú-en-windows). No hay `sudo`: abres una **ventana de PowerShell como
administrador** (clic derecho en Inicio, y después "Terminal (Administrador)" o "Windows PowerShell (Administrador)") y la cierras al terminar.

**Los agentes tienen que funcionar con una cuenta que no sea de administrador.** En la mayoría de los ordenadores con Windows, la cuenta de la
persona lo es. Un agente que trabaja ahí puede pedirle a Windows los permisos de administrador, y un clic en "Sí" se lo da
todo. Fipni se instala igualmente y te avisa cada vez. Para estar seguro, crea una segunda cuenta, normal, en la configuración de Windows,
y ejecuta ahí los agentes.

Un Fipni [ya hecho](install.md) solo necesita la última línea. Las dos primeras lo compilan, en la carpeta con su código fuente. La última línea necesita la ventana del administrador, abierta en la misma carpeta:

```powershell
$env:CGO_ENABLED = 0
go build -o fipni.exe ./cmd/fipni
.\fipni.exe service install
```

Después escribe los comandos de la persona en la ventana del administrador, en la carpeta del programa instalado. Esa copia encuentra
sus datos por sí sola:

```powershell
cd "C:\Program Files\Fipni"
.\fipni setup questions
.\fipni web password --user admin
.\fipni invite bot-name
.\fipni approvals
```

**Donde una guía muestra lo de la izquierda, escribe lo de la derecha:**

| En Linux | En Windows, en esa carpeta |
|---|---|
| `sudo -u fipni /usr/local/bin/fipni ...` | `.\fipni ...` |
| `sudo /usr/local/bin/fipni service ...` | `.\fipni service ...` |
| `/var/lib/fipni` | `C:\ProgramData\Fipni` |
| `/var/lib/fipni/.fipni` | `C:\ProgramData\Fipni\data` |
| `sudo journalctl -u fipni` | `Get-Content "C:\ProgramData\Fipni\fipni.log" -Tail 50 -Encoding UTF8` (añade `-Wait` para seguirlos) |
| `sudoedit -u fipni FILE` | `notepad FILE` |
| `sudo systemctl stop fipni` | `Stop-Service fipni` |
| `sudo systemctl start fipni` | `.\fipni service restart` |

Comprueba que la protección es real, en una ventana normal **de la cuenta con la que funcionan los agentes**:

| Comando | Cómo se ve que ha funcionado |
|---|---|
| `dir C:\ProgramData\Fipni` | acceso denegado |
| `& "C:\Program Files\Fipni\fipni.exe" approvals` | un rechazo (acceso denegado) |
| `whoami /groups \| findstr S-1-5-32-544` | nada. Una línea quiere decir que la cuenta es de administrador |

- **No hagas clic en "Continuar"** cuando Windows diga que no tienes permiso para abrir `C:\ProgramData\Fipni`. No abre
  la carpeta una vez: le da a tu cuenta un permiso sobre ella, para siempre. Para quitarlo, en la ventana del administrador:
  `icacls C:\ProgramData\Fipni /remove:g $env:USERNAME /T`. `service install` también cierra la carpeta. Mientras otros puedan ver lo que hay dentro,
  o cambiar el programa de Fipni, `service restart` se niega y dice qué escribir.
- **Para mover aquí una instalación que ya existe**, copia su carpeta de datos, y no la muevas: un archivo que se mueve conserva los permisos de su
  sitio anterior. Detén el Fipni antiguo, y después: `Stop-Service fipni`, `Rename-Item C:\ProgramData\Fipni\data data-empty`,
  `Copy-Item -Recurse OLD-DATA-FOLDER C:\ProgramData\Fipni\data` (`OLD-DATA-FOLDER` es la carpeta antigua), y `.\fipni service restart`. Si lo usan otros ordenadores, borra
  `C:\ProgramData\Fipni\data\tls` antes del último, y dales el `cert.pem` nuevo.
- **Para actualizar,** guarda antes una copia del programa instalado y haz una copia de seguridad (`.\fipni backup`). Después consigue el Fipni más nuevo, ya
  hecho o como código fuente, e instálalo como arriba. Windows no deja sustituir un programa que está en marcha, así que Fipni le da otro nombre al antiguo, inicia el
  nuevo y borra el antiguo.
- **El cortafuegos de Windows** puede dejar fuera a los otros ordenadores. Fipni no lo cambia. Cuando Fipni está en la red, `service install` y
  `service restart` muestran el comando que los deja entrar.
- **Sin enlaces en `C:\ProgramData\Fipni`.** Los comandos de Fipni se detienen ante uno en la ventana del administrador, porque puede haberlo puesto
  ahí el usuario propio de Fipni. Dicen cuál es y cómo borrarlo. Para las copias de seguridad en otro disco, elige su carpeta como dice el punto siguiente.
- **Las copias de seguridad en otro disco** necesitan una carpeta cerrada para los demás y abierta para Fipni:
  `icacls D:\fipni-backups /inheritance:r /grant "NT SERVICE\fipni:(OI)(CI)M" "*S-1-5-32-544:(OI)(CI)F" "*S-1-5-18:(OI)(CI)F"`.
- **`fipni run` inicia su programa con los permisos de administrador** aquí, y no comprueba quién puede cambiar ese programa. Úsalo solo
  para programas de `C:\Program Files` o `C:\Windows`.
- **El idioma** es el inglés si no dices otra cosa. Para el español, escribe `$env:FIPNI_LANG = "es"` antes de instalar. Si ya está
  instalado, desinstálalo antes: los datos se quedan.
- **Los mensajes** van a un archivo que solo pueden leer Fipni y los administradores. Fipni lo vacía cuando pasa de un megabyte.
- **Fipni está menos encerrado.** También puede escribir donde puede cualquier usuario. Lo que los agentes pueden hacerle a Fipni es lo mismo que en Linux.
- **Después de `service uninstall`,** un servicio que habías cambiado queda escrito en `C:\ProgramData\Fipni\fipni.old`. El comando muestra
  las líneas que borran el resto. Windows puede dejar una carpeta vacía del usuario de Fipni en `C:\Users`.

### Como tú en Windows

Solo para un ordenador donde **ningún agente ejecuta comandos**: así las aprobaciones no están protegidas, como [arriba](#la-manera-sencilla-como-tú).
No necesita al administrador. En una ventana normal de PowerShell, en la carpeta con el programa, la que descomprimiste o la del código fuente de Fipni:

```powershell
.\fipni.exe service install --just-me
```

Entonces Fipni no es un servicio sino una **tarea**: una entrada en la lista del Programador de tareas de Windows, que inicia un programa cuando inicias
sesión. Sus comandos funcionan en la carpeta del programa instalado:

```powershell
cd "$env:LOCALAPPDATA\Programs\Fipni"
.\fipni setup questions
.\fipni service status
.\fipni service restart
.\fipni service stop
.\fipni service uninstall
```

Los datos están en `.fipni`, en tu carpeta personal (`--data CARPETA` elige otro sitio), y los mensajes en
`$env:LOCALAPPDATA\Fipni\fipni.log`. `service uninstall` quita solo la tarea: el programa y los datos se quedan.

- **Solo funciona mientras tienes la sesión iniciada** en la pantalla del ordenador o por Escritorio remoto. Si lo instalas por SSH, arranca la próxima vez que
  inicies sesión, y el comando lo dice.
- **Puede verse una ventana negra un momento** cuando Fipni arranca. Se cierra sola.
- **Después de un error,** Windows vuelve a iniciar Fipni antes de un minuto. El botón "Finalizar" del Programador de tareas no sirve para más tiempo que ese.
  Para detener Fipni, usa `service stop`: se queda apagado hasta que vuelvas a iniciar sesión, o hasta `service restart`.
- **`service restart`, una actualización y `service uninstall` dejan que Fipni termine lo que está haciendo.** Al que no se ha detenido después de 90 segundos
  se le pone fin. Cuando **cierras la sesión o apagas el ordenador**, Windows termina Fipni de golpe, como un corte de luz: lo guardado está a salvo, y una
  petición de ese mismo momento se puede perder.
- **También vale una ventana de administrador,** e instala Fipni para la cuenta a la que pertenece la ventana. Cuando están instalados los dos, añade
  `--just-me` para referirte a este. Una ventana normal basta, y es mejor: la otra puede hacer más daño. No sigue ningún enlace en el lugar de
  `$env:LOCALAPPDATA\Programs`.
- **El nombre de la carpeta de datos** no puede llevar `%` ni `$(`. Windows pondría otra cosa en su lugar.
- **El cortafuegos de Windows:** como arriba, Fipni muestra el comando que deja entrar a los otros ordenadores, y no cambia nada. Ese comando necesita al
  administrador.
- **Una tarea que habías cambiado** se queda como está al actualizar, y `service uninstall` la deja escrita en `$env:LOCALAPPDATA\Fipni`.

GitHub instala, actualiza y quita Fipni de las dos maneras en Windows Server con cada envío (push) a `main` que cambia más que las guías. **A mano, una persona lo probó en un PC
normal** con Windows 11 Home (2026-12-24, v0.1.0-rc.2), solo con un usuario propio: la instalación con la pregunta con la que Windows pide al
administrador, las tres comprobaciones de la tabla de arriba, cerrar la sesión y volver a iniciarla, reiniciar, apagar el ordenador y volver a
encenderlo, y la desinstalación. Todo funcionó. **Nadie ha probado allí todavía:** `--just-me`, una actualización, otros ordenadores que se conectan,
ni Windows 10.

## Contra qué no protege esto

- **Un agente con permisos de administrador**, o uno que averigüe la contraseña.
- **Una sesión de `sudo` aún abierta:** después de escribir la contraseña, `sudo` puede no
  volver a pedirla durante unos minutos en esa terminal. Ejecuta `sudo -k` al terminar, para
  cerrarla.
- **Un agente que ejecuta comandos como tu propio usuario puede cambiar los archivos de
  inicio de tu shell**, por ejemplo para poner un `sudo` falso delante del real y capturar tu
  contraseña. Escribir la ruta completa, `/usr/bin/sudo`, evita la versión sencilla de esto.
  Fipni no puede impedirlo del todo: esta configuración protege contra un agente confundido o
  demasiado entusiasta, no contra un ataque deliberado desde tu propia cuenta.
- **El programa que instalas se ejecuta una vez como administrador.** Un agente que trabaja como tú podría
  cambiar el código fuente o el archivo entre tu compilación y tu `sudo`. Compílalo desde una copia nueva
  del código fuente, e instálalo enseguida.
- **Los agentes que comparten un usuario pueden leer los archivos de clave de los otros**, y
  así actuar como ellos, incluso como quien creó un secreto: para los secretos cuentan como
  uno solo. Para mantener uno aparte, ejecútalo con un usuario propio, como hace esta guía con
  Fipni.
- **Mientras Fipni está parado, cualquier programa de este ordenador puede escuchar en su
  dirección** (un puerto por encima de 1023 no necesita ningún permiso especial) y responder en
  su lugar: recibiría lo que envían los agentes, sus claves incluidas, y podría responderles lo
  que quisiera. Los agentes que comparten tu usuario ganan poco con eso; importa para un agente
  con un usuario propio. Mantén Fipni en marcha mientras los agentes lo usan. `fipni web` no crea
  ningún enlace mientras no hay ningún Fipni en marcha, por la misma razón.
