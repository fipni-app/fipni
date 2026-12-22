# Ejecutar Fipni con su propio usuario

Las aprobaciones, el interruptor de emergencia y deshacer solo son reales si los agentes no
pueden hacer lo que hace una persona. **Un agente que puede ejecutar comandos como el usuario
con el que funciona Fipni puede aprobar sus propios cambios, desactivar el interruptor de
emergencia o editar directamente los datos de Fipni.** Así que en un ordenador donde los agentes
ejecutan comandos, Fipni debe funcionar con un usuario propio, y los comandos de la persona
deben necesitar una contraseña que los agentes no tengan.

Esta guía es para **Linux con systemd** (Fedora, Debian, Ubuntu y la mayoría de los demás).
Usa `sudo`, así que necesita la contraseña del administrador. Cada paso dice cómo se ve que ha
funcionado.

## Qué protege qué

| | Quién puede hacerlo |
|---|---|
| Leer o cambiar los datos, las claves y los ajustes de Fipni | solo el usuario `fipni` (su carpeta está cerrada para todos los demás) |
| Aprobar, rechazar, detener, reanudar, deshacer, cambiar de dueño las páginas de un agente (`fipni transfer-owner`), compartir una carpeta (`fipni share on`, `off`), invitar, revocar, tachar, todos los comandos `fipni secrets`, `fipni run`, y cambiar los paquetes de reglas (`fipni rules on`, `off`, `set`, `remove`) | solo quien puede convertirse en `fipni`: con `sudo` y la contraseña |
| Reanudar agentes, cambiar ajustes, hacer o descargar una copia de seguridad y cambiar la contraseña web en la [página web](web.md) | quien tiene allí la sesión abierta y vuelve a escribir la contraseña web. Unos pocos ajustes de cada día, Descartar y Probar la conexión con la IA solo necesitan la sesión |
| Desbloquear los secretos | Fipni, con `secrets.key`, que solo puede leer el usuario `fipni`; o tú, con la clave de recuperación que guardas en otro sitio |
| Sustituir el programa Fipni | solo el administrador (está en `/usr/local/bin`) |
| Leer páginas y proponer cambios | los agentes, con sus claves, según las reglas |

**Para que esto se sostenga, los agentes no deben tener permisos de administrador:** ni la
contraseña de `sudo`, ni una regla que les deje usar `sudo` sin ella, ni pertenecer a grupos
que equivalgan a lo mismo, como `docker`. Compruébalo con `id` como el usuario con el que
funcionan los agentes. **Tampoco deben llegar a saber la contraseña web:** con ella podrían aflojar los
ajustes que los frenan. Guárdala en un gestor de contraseñas que pregunte antes de darla, no en un
archivo.

## 1. Instala el programa donde solo el administrador pueda cambiarlo

En la carpeta con el código fuente de Fipni:

```bash
CGO_ENABLED=0 go build -o fipni ./cmd/fipni
sudo install -o root -g root -m 0755 fipni /usr/local/bin/fipni
/usr/local/bin/fipni version
```

Si ha funcionado: el último comando muestra `Fipni version` (o `Fipni versión`) y un número.

## 2. Crea el usuario `fipni`

```bash
sudo useradd --system --home-dir /var/lib/fipni --create-home --shell /usr/sbin/nologin fipni
sudo chmod 700 /var/lib/fipni
```

Si ha funcionado: `sudo ls -ld /var/lib/fipni` muestra `drwx------` y `fipni fipni`. El usuario
no puede iniciar sesión y no tiene `sudo`.

La carpeta de datos de Fipni será `/var/lib/fipni/.fipni` (`.fipni` en la carpeta personal del
usuario, lo que Fipni usa por defecto), y sus copias de seguridad `/var/lib/fipni/.fipni-backups`.

## 3. Ajustes

Rellénalos con el asistente de configuración ([setup.md](setup.md)), ejecutado como `fipni`:
un agente puede llevar la charla, y tú ejecutas los dos comandos que te dé. También crea la
carpeta de datos:

```bash
sudo -u fipni /usr/local/bin/fipni setup questions
sudo -u fipni /usr/local/bin/fipni setup apply --backup-every 12h
```

Si ha funcionado: `Saved in /var/lib/fipni/.fipni/config.json` (en español, `Guardado en`), con
cada cambio en una lista. Para verlo en español con `sudo`: [setup.md](setup.md). Si todas las
respuestas son ya las que Fipni usa por defecto (`--backup-every 24h`, por ejemplo) y aún no hay
`config.json`, dice `Nothing to write` (en español, `Nada que escribir`), con los pasos siguientes,
y no crea ningún archivo ni carpeta. No pasa nada: Fipni usa esos valores, y crea su carpeta de datos
al arrancar (paso 4).

O, si ya tienes un `config.json` (por ejemplo, con `network_listen`), cópialo:

```bash
sudo install -d -o fipni -g fipni -m 0700 /var/lib/fipni/.fipni
sudo install -o fipni -g fipni -m 0600 config.json /var/lib/fipni/.fipni/config.json
```

**Mover una instalación que ya existe** (en vez de empezar de cero): detenla y copia toda su
carpeta de datos, como `fipni`:

```bash
sudo cp -a OLD-DATA-FOLDER /var/lib/fipni/.fipni
sudo chown -R fipni:fipni /var/lib/fipni/.fipni
```

Después **crea un certificado de red nuevo**, porque los agentes pueden haber leído la clave
privada antigua: `sudo mv /var/lib/fipni/.fipni/tls /var/lib/fipni/tls-old` (Fipni crea uno nuevo
al arrancar), y da a cada uno de los otros ordenadores el `cert.pem` nuevo. Borra la carpeta de
datos antigua cuando todo vaya bien, para que nadie la use por error.

## 4. Inícialo como servicio

```bash
sudo install -o root -g root -m 0644 internal/service/fipni.service /etc/systemd/system/fipni.service
sudo systemctl daemon-reload
sudo systemctl enable --now fipni
systemctl status fipni
```

Si ha funcionado: `active (running)`. Fipni arranca ahora con el ordenador, y vuelve a arrancar
solo si se detiene por un error, por ejemplo cuando la dirección de Tailscale aún no está
activa. Sus mensajes: `sudo journalctl -u fipni` (añade `-f` para seguirlos). Sin `sudo`, algunos
sistemas, como Debian, no te muestran ninguno. Para que hable en español, cambia en el archivo
de servicio la línea `Environment=FIPNI_LANG=en` por `Environment=FIPNI_LANG=es` antes de
instalarlo.

**No debe haber ninguna línea `WARNING: approvals are not protected`** (en español, `AVISO:
las aprobaciones no están protegidas`) en esos mensajes. Si la hay, alguien que no es el
administrador puede cambiar el archivo del programa, o una carpeta del camino hasta él. La línea dice
cuál: repite el paso 1, o devuelve esa carpeta al administrador.

## 5. Los comandos de la persona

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
abrirlos.

## 6. Comprueba que la protección es real

Ejecuta esto **como el usuario con el que funcionan los agentes** (normalmente el tuyo):

| Comando | Si ha funcionado |
|---|---|
| `ls /var/lib/fipni` | `Permission denied` |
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

Después compila como en el paso 1, instala con la misma línea `sudo install` y
`sudo systemctl restart fipni`. Fipni copia su base de datos antes de actualizarla. Si la versión
nueva cambia la base de datos, la misma lista muestra un `fipni.db.before-upgrade-from-N` nuevo,
con la fecha del reinicio: esa copia (o la copia de seguridad, si se editaron páginas desde
entonces) y el programa que guardaste son la vuelta atrás
([backups.md](backups.md#volver-a-una-versión-anterior-de-fipni)). El arranque también nombra estas
copias con sus fechas (`sudo journalctl -u fipni -n 30`), y muestra un AVISO si una copia más antigua
estaba en medio y no se hizo una nueva.

**Dale un momento después de reiniciar.** El servidor copia y actualiza la base de datos al
arrancar, y hasta que lo hace, los comandos que abren ellos mismos la base de datos (como
`fipni todos`, `fipni rules` o `fipni invite`) se niegan con "primero hay que actualizar la base
de datos". No pasa nada: no cambiaron nada. Espera a que `sudo journalctl -u fipni -n 20` muestre que
Fipni está funcionando, y vuelve a ejecutar el comando. (El propio consejo del mensaje,
"ejecuta fipni serve una vez", ya lo está haciendo el servicio.) Se vio en la actualización de
M7: funcionó unos segundos después.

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
- **macOS y Windows** no los cubre esta guía.
