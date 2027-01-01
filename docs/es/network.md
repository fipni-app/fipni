# Agentes en otros ordenadores

Por defecto, solo se pueden conectar los agentes del propio ordenador de Fipni. Puedes añadir
una **segunda dirección para otros ordenadores**. Siempre está cifrada (HTTPS), y no hay ningún
ajuste para desactivar eso. Funciona en una red de casa o de oficina, y en una red privada como
Tailscale. No necesita internet. La dirección local `http://127.0.0.1:8765` sigue como está. Si ya usas
Nginx, Caddy o Tailscale Serve, eso puede hacerlo en su lugar: [reverse-proxy.md](reverse-proxy.md).

> ⚠️ **Ten claro lo que permite una clave.** Cualquier agente cuya clave tenga el permiso `pages-read`, y lo tiene si no elegiste otra cosa, puede leer **todas**
> las páginas. Cambiar la página de otro agente espera tu aprobación (por defecto; consulta el
> README). Da claves solo a agentes, y ordenadores, en los que confíes para eso.

> ⚠️ **Si un agente también puede ejecutar comandos en el ordenador de Fipni** (SSH, una shell
> remota) como el usuario de Fipni o como administrador, las claves y las aprobaciones no lo
> frenan: puede cambiar los datos o ejecutar él mismo comandos `fipni`. Ejecuta Fipni con su
> propio usuario: [own-user.md](own-user.md).

## 1. Actívala (en el ordenador de Fipni)

Añade a `config.json`, en la carpeta de datos, con tus propios valores (o usa el asistente, que muestra las direcciones de este ordenador:
`fipni setup apply --network-listen ... --network-names ...`, [setup.md](setup.md)):

```json
{
  "network_listen": "PRIVATE-ADDRESS:8766",
  "network_names": ["HOST-NAME"]
}
```

- `PRIVATE-ADDRESS`: una dirección privada de este ordenador. Para Tailscale, el comando
  `tailscale ip -4` la muestra. Las direcciones públicas se rechazan. Para un ordenador cuya
  dirección cambia, o que está en varias redes: [cualquier IP](#cualquier-ip), más abajo.
- `HOST-NAME` (opcional): el nombre que usan otros ordenadores para este, en minúsculas.
  Añade ya todos los nombres que vayas a usar: **cambiar los nombres supone un certificado
  nuevo.** Aquí también puede ir una dirección privada. Es para [un contenedor](docker.md), donde Fipni no puede ver
  la dirección de este ordenador; en los demás casos, Fipni pone él mismo las
  direcciones en el certificado.

Un ordenador que solo puede llegar a este **por su nombre** necesita ese nombre en
`network_names`.

Para crear el certificado y ver qué cubre **sin iniciar el servidor** ni abrir ningún puerto:

```bash
fipni cert --data FOLDER
```

Después inicia (o reinicia) `fipni serve`. Muestra la dirección cifrada y la ruta de
`cert.pem`.

Si esa única dirección no está disponible cuando Fipni arranca (por ejemplo, Tailscale aún no está
activo), Fipni **no arranca** y dice por qué.

### Cualquier IP

Con `"network_listen": "0.0.0.0:8766"`, Fipni escucha en **todas las direcciones IPv4 que tenga este
ordenador, también las que reciba más adelante**. Es para un ordenador cuya dirección cambia, uno que
está en varias redes a la vez (la de casa y Tailscale), o un contenedor. Está desactivado mientras no lo
elijas, y cifrado como lo demás. **Si basta con una dirección, usa una**: deja Fipni solo en esa red.

> ⚠️ **Entonces, todos los que estén en cada red a la que se una este ordenador pueden llegar a
> Fipni**, también en el Wi-Fi de una cafetería. Siguen necesitando una clave o la contraseña web.

**Internet se queda fuera.** Fipni corta toda conexión que llegue a una dirección pública de este
ordenador, o que venga de una, antes de leer un solo byte: quien esté ahí ni siquiera recibe el
certificado. Si este ordenador tiene una dirección IPv4 pública, Fipni te avisa al arrancar. Visto desde
internet, el puerto sigue pareciendo abierto; un cortafuegos puede cerrarlo. Dos cosas que Fipni no puede
ver:

- **Algo intermedio que oculta quién llama.** Algunos routers, VPN y programas de contenedores pasan las
  conexiones con una dirección privada propia ([docker.md](docker.md)). Así que nunca abras este puerto a
  internet en el router.
- **Vecinos de tu proveedor de internet.** Algunos, sobre todo los móviles, dan a sus clientes direcciones
  del mismo rango que usa Tailscale (de `100.64.0.0` a `100.127.255.255`). Esas cuentan como privadas.

**El certificado** cubre `network_names`, este mismo ordenador (`127.0.0.1` y `localhost`) y las
direcciones IPv4 privadas que tenga **cuando se crea el certificado** (no las de una conexión de red
apagada). Quien pueda conectarse puede leerlas en él. Así que únete antes a las redes que vayas a usar, y da un nombre si puedes: un nombre sigue
funcionando cuando cambia una dirección. Si una dirección cambia después, Fipni arranca igualmente y dice
cuál no cubre el certificado; `fipni cert` también lo dice. Los programas que se conecten ahí reciben un
error de certificado, mientras que los nombres y las demás direcciones siguen funcionando. Para cubrirla,
[sustituye el certificado](#el-certificado).

- **De una dirección a cualquier IP:** el certificado que tienes se queda, así que los otros ordenadores
  no notan nada. No cubre `127.0.0.1` ni `localhost`, y Fipni lo dice: en este ordenador, sigue usando
  `http://127.0.0.1:8765`.
- **Aún sin red y sin nombre:** no hay nada que poner en un certificado, así que Fipni no arranca hasta
  que lo haya.
- **Solo IPv4.** `[::]`, todas las direcciones IPv6, se rechaza, porque la mayoría de los ordenadores
  tienen una pública. Un programa que encuentra las dos con un mismo nombre pasa a IPv4 por su cuenta. Para
  IPv6, da una dirección privada, como `[fd00::5]:8766`.

## La manera rápida: una sola orden

Con el programa `fipni` en el otro ordenador, `fipni connect` hace los pasos 2 a 5:

1. En el ordenador de Fipni: `fipni invite bot-name`. Debajo del código muestra la orden para otro ordenador:

   ```bash
   fipni connect --url https://HOST-NAME:8766 --fingerprint 64-SIGNOS --save ~/bot-name.key
   ```

2. Escríbela en el otro ordenador, y pega el código cuando te lo pida. Guarda el certificado y la clave, los
   prueba y muestra lo que hay que darle al programa del agente
   ([connect.md](connect.md#con-una-sola-orden)).

**La huella** representa al certificado: ningún otro tiene la misma. `fipni connect` descarga el certificado de
la dirección y rechaza cualquier otro, antes de enviar nada, así que no hay que copiar nada. La huella no es
secreta, pero, como el código, tiene que venir de tu propio Fipni: envía las dos cosas por un camino de confianza.
`fipni cert` también la muestra.

Los pasos de abajo hacen lo mismo a mano, para un ordenador sin el programa `fipni`, o si algo no funciona.

## 2. Dale el certificado al otro ordenador

Copia `cert.pem` de la carpeta `tls` de la carpeta de datos, por ejemplo como `fipni-cert.pem`.
**No es secreto**, pero debe llegar sin cambios, por un camino de confianza. Nunca copies
`key.pem`.

## 3. Prueba la conexión (no hace falta clave)

En el otro ordenador:

```bash
curl -sS --cacert fipni-cert.pem -w '  [%{http_code}]\n' https://HOST-NAME:8766/api/v1/pages
```

**Si funciona, sale `[401]`** con un mensaje de que falta la clave. Significa que el ordenador
llegó a Fipni y confía en él.

| Lo que ves | Causa probable |
|---|---|
| Se queda colgado, o "connection timed out" | Un cortafuegos en el ordenador de Fipni, o las reglas de acceso de la red privada, bloquean el puerto |
| "Connection refused" | Fipni no está en marcha con `network_listen`, o la dirección o el puerto están mal |
| "Connection reset by peer" | Con [cualquier IP](#cualquier-ip): una de las dos direcciones es pública. Los mensajes de Fipni nombran las dos, como mucho una vez por hora |
| Un error de certificado | `fipni-cert.pem` equivocado, o el nombre de la dirección no está en `network_names`, o la dirección es más nueva que el certificado: `fipni cert` muestra lo que cubre |
| "Could not resolve host" | Allí no se conoce ese nombre; usa la dirección |

Tailscale en modo "userspace networking", habitual en contenedores y en algunas máquinas en la
nube, solo deja que los programas se conecten hacia fuera a través de su ajuste de proxy.
Consulta la documentación de Tailscale para esa máquina.

## 4. Invita a cada agente

**Una invitación y una clave para cada agente**, aunque haya varios agentes en un mismo
ordenador. Así sabe Fipni quién hizo qué.

En el ordenador de Fipni: `fipni invite bot-name` (añade `--data CARPETA` antes del nombre si
hace falta). El código sirve una vez, durante 24 horas.

En el otro ordenador, **con el programa `fipni`** ([una sola orden](#la-manera-rápida-una-sola-orden) lo hace
todo; esta consigue solo la clave):

```bash
fipni join --url https://HOST-NAME:8766 --ca fipni-cert.pem --save bot-name.key
```

**O solo con `curl` y `python3`** (shell bash). La clave va directamente a un archivo que solo
tú puedes leer, y no se muestra:

```bash
if [ -e bot-name.key ]; then echo "bot-name.key already exists"; else
  read -rsp 'Invite code: ' CODE; echo
  printf '{"code":"%s"}' "$CODE" |
    curl -sS --cacert fipni-cert.pem --data-binary @- https://HOST-NAME:8766/api/v1/join |
    (umask 077; python3 -c 'import sys,json
r=json.load(sys.stdin)
if "key" not in r: sys.exit("refused: "+r["error"]["message"])
open("bot-name.key","x").write(r["key"]+"\n"); print("joined as",r["agent"])')
  unset CODE
fi
```

Mantén los archivos de clave fuera de los chats, de las carpetas compartidas y de los
repositorios de código.

## 5. Úsalo

Los agentes que hablan MCP se conectan a `https://HOST-NAME:8766/mcp` con la cabecera
`Authorization: Bearer <clave>` y deben confiar en `fipni-cert.pem`: consulta
[connect.md](connect.md). Cualquier otra cosa que pueda hacer peticiones HTTPS puede usar la
[API REST](api.md). Por ejemplo:

```bash
curl -sS --cacert fipni-cert.pem -H @<(printf 'Authorization: Bearer %s' "$(cat bot-name.key)") \
  https://HOST-NAME:8766/api/v1/agents
```

## El certificado

Fipni lo crea él mismo la primera vez, para 10 años. No puede avalar nada más que a este Fipni:
está marcado como incapaz de firmar otros certificados. Fipni nunca lo sustituye por su cuenta,
y avisa al arrancar cuando quedan menos de 90 días.

**Para sustituirlo** (nombres o dirección nuevos, caducidad, o un `key.pem` filtrado): detén
Fipni, saca la carpeta `tls` de la carpeta de datos, inicia Fipni y da a cada ordenador el
`cert.pem` nuevo. Los agentes conservan sus claves; un programa que esté en marcha tiene que
iniciarse de nuevo para leer el archivo nuevo.
Con `fipni connect`: en el ordenador del agente, aparta el `fipni-cert.pem` antiguo y ejecútalo otra vez con la
huella nueva, que muestra `fipni cert`. No pide ningún código.

**Las copias de seguridad no incluyen el certificado ni su clave.** Después de restaurar, Fipni
crea uno nuevo, y cada agente lo necesita, junto con una invitación nueva.

### En un Mac

**El `python3` y el `openssl` del propio Mac** (los de `/usr/bin`) rechazan todos los certificados
que Fipni creó antes del 2026-12-22, aunque se les dé el `cert.pem` correcto: Python dice
`CERTIFICATE_VERIFY_FAILED`. Esos certificados tienen una línea, "Key Usage" (uso de la clave), que
estos dos programas no admiten. Ahora Fipni la omite. Para ver de qué tipo es el tuyo:

```bash
openssl x509 -in fipni-cert.pem -noout -text | grep -A1 'X509v3 Key Usage'
```

Si muestra `Digital Signature`, es del tipo antiguo. Si no muestra nada, es del nuevo.

**Actualizar Fipni no cambia el certificado que ya tienes.** El tipo antiguo funciona en todo lo
demás: Claude Code, `curl` y el Python de Homebrew lo aceptan. Si necesitas el `python3` o el
`openssl` del propio Mac, sustitúyelo como se explica arriba. Si no, no hay nada que hacer.

**Safari**, y otras aplicaciones que usan la lista de certificados de confianza del propio Mac, no
aceptan ningún certificado de servidor que dure más de 825 días
([las reglas de Apple](https://support.apple.com/103769)), y el de Fipni dura 10 años. Añadirlo al
llavero del Mac no debería servir. No hemos probado Safari: si no te deja entrar en la página web,
usa otro navegador.

**Si `key.pem` puede haberse filtrado, sustituye el certificado de inmediato.** Los programas que
aparecen en "Probado" rechazan un certificado que otra persona haya firmado con esa clave. Por lo
que se lee en su código, el `python3` y el `openssl` del propio Mac probablemente no lo comprueban.

## Probado

El 2026-12-01, **en un solo ordenador, por su dirección interna**: Claude Code 2.1.333 (MCP),
curl 8.18.0, Python 3.14.10 con comprobación estricta de certificados y OpenSSL 3.5.9 aceptaron
el certificado solo cuando se les dio.

El 2026-12-01, **desde un segundo ordenador por Tailscale, por nombre de equipo** (el paso 3 de
arriba): el agente del otro ordenador obtuvo `[401]` con el mensaje de Fipni de que falta la
clave cuando tenía `cert.pem`, y una conexión rechazada sin él. La huella del certificado
coincidía en los dos ordenadores. Los mismos dos resultados se repitieron en el ordenador de
Fipni.

El 2026-12-02, **un agente de prueba, en su propio ordenador,** se unió con una invitación (paso 4) y usó
su clave por la API REST (paso 5); sus acciones están en el registro de actividad con su
propio nombre. Que las peticiones salieran de su ordenador depende de lo que contó: Fipni no
anota direcciones.

El 2026-12-22, **en un solo ordenador, con el certificado que Fipni crea ahora**: Claude Code
2.1.355 (MCP) se conectó cuando lo tenía. Sin él rechazó el servidor, y rechazó un certificado
firmado con la clave robada de Fipni. curl 8.18.0, Python 3.14.10 con comprobación estricta de
certificados, OpenSSL 3.5.9 y Node 22.22.2 hicieron lo mismo; en Linux, las pruebas de Fipni
vuelven a preguntar a estos cuatro en cada cambio.

El 2026-12-22, **cualquier IP, en un solo ordenador, con contenedores como los otros dispositivos**, cada
uno en su propia red: dispositivos de dos redes privadas se unieron y usaron REST y MCP, por dirección y por
nombre. Las conexiones desde una dirección pública, hacia una dirección pública, y desde una pública hacia
la privada (como cuando un router las pasa) se cortaron todas sin respuesta ni certificado. Cuando el
ordenador pasó a otra red, el mismo certificado funcionó por nombre.

El 2026-12-23, **`fipni connect` en un solo ordenador**, con la huella: Claude Code 2.1.357, Codex 0.179.0, Grok
Build 1.0.116 y OpenCode 2.6.6 se conectaron con lo que mostró, y sin el certificado rechazaron el servidor.
`fipni connect` rechazó un servidor con otro certificado, y no le envió nada.

**Los programas del propio Mac** se prueban en el Mac de GitHub una vez por semana, a mano, y para la etiqueta de una versión: su
`python3` y su `openssl` tienen que aceptar el certificado de ahora y rechazar uno antiguo, y su
`curl` tiene que aceptar los dos.
[Los resultados están aquí](https://github.com/fipni-app/fipni/actions/workflows/macos.yml): abre una
ejecución, luego "check" y luego el paso "the Mac's own programs and the certificate".

**Todavía sin probar:** MCP, y `fipni connect`, desde otro ordenador; Safari; clientes de Windows.
