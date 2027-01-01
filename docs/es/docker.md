# Fipni en Docker

Docker ejecuta un programa en una caja propia, un **contenedor**. La imagen de Fipni (aquello con lo que se crea
un contenedor) tiene el programa Fipni, los textos de sus licencias y nada más. Es para ordenadores Intel y AMD y
para los ARM de 64 bits, como una Raspberry Pi o un Mac con Apple silicon. **Con Podman**, escribe `podman` en lugar
de `docker`, y `podman-compose` en lugar de `docker compose`.

A Fipni en un contenedor se llega **solo por conexión cifrada** (HTTPS), también desde el mismo ordenador. Por eso
todos los agentes necesitan el certificado de Fipni, `cert.pem` (paso 3).

> ⚠️ **Nunca abras el puerto de Fipni a internet en el router.** Fuera de un contenedor, Fipni puede cortar él
> mismo lo que viene de internet. Dentro, a menudo no puede distinguirlo: muchos programas de contenedores pasan todas
> las conexiones con una dirección privada propia. Entonces solo una clave o la contraseña web se interpondrían.

> ⚠️ **Quien pueda ejecutar comandos `docker` en este ordenador puede aprobar cambios y leer todos los secretos:**
> basta con `docker exec fipni fipni approve 12`. [Quién puede aprobar](#quién-puede-aprobar), más abajo, dice cuándo
> tus agentes están entre ellos.

## 1. Consigue la imagen

Docker consigue la imagen ya hecha, `ghcr.io/fipni-app/fipni`, por sí solo en el paso 2. Solo hace falta el archivo
`docker-compose.yml`, en una carpeta propia:

```bash
mkdir fipni
cd fipni
curl --proto '=https' -fsSLO https://raw.githubusercontent.com/fipni-app/fipni/main/docker-compose.yml
```

**O construye tú la imagen,** en lugar de esas tres líneas. Tarda uno o dos minutos y no necesita Go:

```bash
git clone https://github.com/fipni-app/fipni
cd fipni
docker build -t ghcr.io/fipni-app/fipni .
```

Todo lo que sigue se escribe en esa carpeta, donde está `docker-compose.yml`. En ese archivo, pon `FIPNI_LANG` (`en` o
`es`) y `TZ`, tu zona horaria, como `Europe/Madrid`; si no, Fipni muestra sus horas en UTC.

## 2. El comando de configuración, una vez

Un Fipni nuevo solo deja entrar a su propio ordenador. Aquí ese es el contenedor, así que **nada puede conectarse
hasta que ejecutes esto**:

```bash
docker compose run --rm fipni setup apply --network-listen 0.0.0.0:8766 --network-names localhost
```

Éxito: `Guardado en /data/fipni/config.json`. `0.0.0.0` significa todas las direcciones *del contenedor*, y a eso se
refiere el aviso de Fipni sobre [cualquier IP](network.md#cualquier-ip). Quién puede conectarse de verdad lo decide la
línea `ports` de `docker-compose.yml`: solo este ordenador, hasta que la cambies.

**Si se van a conectar otros ordenadores, di ya cómo llamarán a este**: con nombres, con direcciones privadas o con
ambos. Van en el certificado, y añadir uno más tarde supone un certificado nuevo:

```bash
docker compose run --rm fipni setup apply --network-listen 0.0.0.0:8766 --network-names localhost,mypc,192.168.1.20
```

Las demás preguntas del asistente ([setup.md](setup.md)) funcionan igual. Deja `backup_dir` como está: en cualquier
otro sitio, las copias se perderían con el contenedor.

## 3. Inícialo

```bash
docker compose up -d
```

Dale unos segundos: Fipni crea su certificado al arrancar. Después sácalo y prueba la conexión:

```bash
docker cp fipni:/data/fipni/tls/cert.pem - | tar -xO > fipni-cert.pem
curl -sS --cacert fipni-cert.pem -w '  [%{http_code}]\n' https://localhost:8766/api/v1/pages
```

**El éxito es `[401]`**, con un mensaje de que falta la clave. La primera línea termina así para que el
archivo sea tuyo aunque necesites `sudo docker`.

Después elige el nombre y la contraseña de la página web, e invita a cada agente:

```bash
docker exec -it fipni fipni web password --user admin
docker exec -it fipni fipni invite bot-name
```

La página web está en `https://localhost:8766/web/login`. La primera vez, el navegador avisa sobre el certificado propio
de Fipni; es lo esperado.

**Un agente en este ordenador:** si aquí también está el programa `fipni`, escribe la segunda orden que muestra la
invitación, la que tiene `https://` y `--fingerprint` ([connect.md](connect.md#con-una-sola-orden)). La primera solo sirve
dentro del contenedor. La segunda lleva el primer nombre que hayas dado además de `localhost`, para otro ordenador: en
este, pon `localhost` en su lugar. Sin el programa, los agentes usan `https://localhost:8766` con `fipni-cert.pem`:
[network.md](network.md#4-invita-a-cada-agente), desde el paso 4.

**De las direcciones que muestra Fipni, usa las que tienen `https://` y un nombre que hayas dado tú.**
`http://127.0.0.1:8765` y la dirección del propio contenedor, como `172.18.0.2`, solo sirven dentro.

## Otros ordenadores

Añade una línea a `ports` en `docker-compose.yml`, con **una dirección privada de este ordenador**, y vuelve a ejecutar
`docker compose up -d`:

```yaml
    ports:
      - "127.0.0.1:8766:8766"
      - "192.168.1.20:8766:8766"
```

Para Tailscale, añade también una línea con esa dirección. Los nombres y las direcciones tienen que estar en el
certificado (paso 2).

- **Nunca omitas la dirección** (`8766:8766`). Eso abre el puerto en todas las redes a las que se una este ordenador, y a
  internet si tiene una dirección pública.
- **No cuentes con un cortafuegos como `ufw` o `firewalld`.** Docker abre sus puertos
  [por delante de sus reglas](https://docs.docker.com/engine/network/packet-filtering-firewalls/). Lo que deja fuera a
  los demás es la dirección de la línea `ports`.
- **Si la dirección no está** cuando arranca el contenedor (Tailscale aún no está activo, o el router le dio otra a este
  ordenador), el contenedor no arranca.

Un proxy inverso va delante de la dirección cifrada: [reverse-proxy.md](reverse-proxy.md), sección 5.
**Piénsalo dos veces antes de poner su dirección en `trusted_proxies`.** Todo lo que entra por la línea `ports` puede llegar a
Fipni desde una sola dirección del propio Docker, como `172.18.0.1`, lo envíe quien lo envíe. Con esa en la lista, todos los
que lleguen al puerto cuentan como el proxy, pueden decir que están en cualquier dirección, y así saltarse el bloqueo del
inicio de sesión. Ponla solo si la línea `ports` no tiene más que `127.0.0.1`, de modo que solo llegan los programas de este
ordenador. Un proxy en un contenedor de la misma red de Docker tiene una dirección propia, y esa sí puedes ponerla.

## Los comandos de Fipni

| Tipo | Cómo |
|---|---|
| La mayoría | `docker exec -it fipni fipni COMANDO`, como `docker exec -it fipni fipni approvals` |
| Los que necesitan Fipni parado, como `reindex`, `redact`, `export` y `restore` | `docker compose stop`, después `docker compose run --rm fipni COMANDO`, después `docker compose up -d` |

Los mensajes de Fipni no saben nada de Docker: donde uno diga `fipni invite NOMBRE`, escribe
`docker exec -it fipni fipni invite NOMBRE`, y para reiniciar Fipni, `docker compose restart`.

`fipni run` no sirve aquí: inicia otro programa, y en la imagen no hay ninguno. Los agentes sí pueden obtener secretos con
su propia clave ([secrets.md](secrets.md)).

## Quién puede aprobar

Las aprobaciones, el interruptor de emergencia y los secretos solo te protegen de los agentes que **no pueden** ejecutar
comandos `docker` sobre el contenedor:

| Cómo funciona el contenedor | Un agente que puede ejecutar comandos como tú |
|---|---|
| Docker en Linux, tu cuenta no está en el grupo `docker`, `sudo` pide una contraseña | **no puede** aprobar |
| Docker en Linux, tu cuenta está en el grupo `docker` | puede aprobar |
| Docker en Linux sin el administrador ("rootless"), con tu propia cuenta | puede aprobar |
| Docker Desktop (Mac, Windows) | puede aprobar |
| Podman con tu propia cuenta | puede aprobar |
| Podman con `sudo`, que pide una contraseña | **no puede** aprobar |

**Fipni no puede ver cuál de ellos es, así que no avisa.** Donde la respuesta es "puede aprobar", toma las aprobaciones
como buenos modales, no como una cerradura; o dale a Fipni un usuario propio sin contenedor ([own-user.md](own-user.md)).
Los agentes que solo tienen una clave, en este ordenador o en otro, siempre están sujetos a ella.

Dentro, Fipni funciona con un usuario propio (el número 65532), sin ninguno de los poderes del administrador, y solo puede
escribir en su volumen.

## El volumen

Todo lo que guarda Fipni está en un volumen (el almacén propio de Docker), `fipni_data`: los datos en `/data/fipni`, y las
copias de seguridad en `/data/fipni-backups`. Sobrevive a un reinicio, a un contenedor nuevo y a `docker compose down`.
**`docker compose down -v` lo borra para siempre, también las copias.** Así que saca las copias de este ordenador de vez en
cuando:

```bash
docker exec -it fipni fipni backup
docker cp fipni:/data/fipni-backups .
```

En la imagen no hay ninguna shell. Para mover o editar un archivo del volumen, toma prestada la de una imagen pequeña, `busybox`, con Fipni parado.
**Deja `--user 65532:65532` en esos comandos:** es el usuario propio de Fipni. Un archivo que el administrador copie o cree ahí
puede ser uno que Fipni no pueda abrir, y entonces no arranca.

**Un certificado nuevo** (nombres o direcciones nuevos, o un `key.pem` filtrado). Después, todos los ordenadores necesitan
el `cert.pem` nuevo:

```bash
docker compose stop
docker run --rm --user 65532:65532 -v fipni_data:/data docker.io/library/busybox mv /data/fipni/tls /data/tls-old
docker compose run --rm fipni setup apply --network-names localhost,mypc,192.168.1.20
docker compose up -d
```

**Restaurar una copia** ([backups.md](backups.md#restaurar) dice qué vuelve y qué no). `FILE.zip` es un nombre de la lista
que muestra la segunda línea:

```bash
docker compose stop
docker compose run --rm fipni backups
docker run --rm --user 65532:65532 -v fipni_data:/data docker.io/library/busybox mv /data/fipni /data/fipni-old
docker compose run --rm fipni restore /data/fipni-backups/FILE.zip
docker compose up -d
```

Una copia no tiene ni el certificado ni las claves: saca otra vez el `cert.pem` nuevo (paso 3), y vuelve a invitar a cada
agente. Si después nada puede conectarse, la copia es de un Fipni configurado de otra manera: repite el paso 2.

**Los ajustes que solo cambia una persona**, como `approval_for` y `trusted_proxies`, están en la
[página de Ajustes](web.md#ajustes) de la web, donde cuentan al momento. Para editar el archivo mismo, por ejemplo cuando un
error en él no deja arrancar a Fipni:

```bash
docker compose stop
docker run --rm -it --user 65532:65532 -v fipni_data:/data docker.io/library/busybox vi /data/fipni/config.json
docker compose up -d
```

## Reiniciar y actualizar

Docker vuelve a iniciar Fipni con el ordenador. Podman solo lo hace después de
`systemctl --user enable podman-restart` y `loginctl enable-linger`.

**Para actualizar**, guarda un camino de vuelta, consigue la versión nueva e iníciala. Los datos se quedan:

```bash
docker exec -it fipni fipni backup
docker tag ghcr.io/fipni-app/fipni fipni-before-upgrade
docker compose pull
docker compose down
docker compose up -d
```

Si construyes tú la imagen, escribe `git pull` y `docker build -t ghcr.io/fipni-app/fipni .` en lugar de la tercera línea.

No quites `down`: sin él, `podman-compose` sigue con la versión anterior y no lo dice. Para ver cuál está en marcha:
`docker exec fipni fipni version`. [backups.md](backups.md#volver-a-una-versión-anterior-de-fipni) dice cómo volver atrás.

## Qué más cambia en un contenedor

- **El ayudante de IA:** `127.0.0.1` es el propio contenedor, así que un servidor de modelos de este ordenador tiene otro
  nombre: `http://host.containers.internal:1234` con Podman, `http://host.docker.internal:1234` con Docker. Docker en Linux
  solo conoce ese nombre con la línea `extra_hosts: ["host.docker.internal:host-gateway"]` debajo de `fipni:` en
  `docker-compose.yml`. El servidor tiene que escuchar en algo más que `127.0.0.1`. Fipni dice entonces que el texto de las
  páginas sale de este ordenador, porque no puede saber más. **Aquí solo funcionan las direcciones `http://`:** la imagen no
  tiene la lista de las autoridades que firman certificados, así que Fipni no confía en ningún servidor `https://`. Sin
  cifrado, deja el servidor de modelos en este ordenador o en una red en la que confíes.
- **El bloqueo del inicio de sesión** puede contar a todos como uno: para Fipni, todas las conexiones pueden venir de la
  misma dirección, y la lista de dispositivos con sesión muestra esa.
- **"El certificado de Fipni no cubre 172..."** en los mensajes, tras un contenedor nuevo: Docker le dio otra dirección por
  dentro. Nadie usa esa, así que no hay nada que hacer.

## Cuando algo va mal

`docker logs fipni` muestra lo que dice Fipni.

| Lo que ves | Causa probable |
|---|---|
| La conexión se corta enseguida ("connection reset", "broken pipe"), y los mensajes dicen "Solo este ordenador puede conectarse" | Te saltaste el paso 2: hazlo, y después `docker compose restart` |
| "Connection refused" | El contenedor no está en marcha, o la línea `ports` tiene otra dirección |
| "Client sent an HTTP request to an HTTPS server" | La dirección tiene que empezar por `https://` |
| Un error de certificado | Falta `fipni-cert.pem`, es uno viejo, o el nombre no está en él: `docker exec fipni fipni cert` muestra lo que cubre |
| `cannot assign requested address` al arrancar | Una dirección de `ports` no es ahora mismo de este ordenador |
| `permission denied` en `/data/fipni` | Pusiste una carpeta tuya en lugar del volumen. Tiene que ser del usuario de Fipni: `sudo chown 65532:65532 FOLDER`, o con Podman en tu propia cuenta `podman unshare chown 65532:65532 FOLDER` |

## Probado

El 2026-12-22, en un ordenador Linux, con Docker 29.10.2 y Podman 5.8.9: todo lo que prueba `scripts/docker-test.sh`, y los
comandos de esta página, uno tras otro (todos menos los de `git` y los dos de Podman para arrancar con el ordenador). El script
construye la imagen, la usa de verdad (REST, MCP, la página web, copias de seguridad), comprueba lo que debe rechazarse, y
comprueba que las páginas, las claves y las copias siguen ahí tras un reinicio y en un contenedor nuevo. La imagen para ARM
funcionó allí en un procesador imitado.

El 2026-12-24, con Docker 29.10.2: la imagen ya hecha de la v0.1.0-rc.2 tal como llega de ghcr.io, en Intel/AMD, hasta un Fipni que
responde, y una actualización con `docker compose pull`.

**GitHub ejecuta el mismo script** con Docker en Intel/AMD y en ARM en cada push a `main` que cambia más que las guías:
[los resultados están aquí](https://github.com/fipni-app/fipni/actions/workflows/docker.yml).

**Sin probar:** Docker Desktop, un segundo ordenador real, y el arranque con el ordenador.
