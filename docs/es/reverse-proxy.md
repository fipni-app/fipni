# Detrás de un proxy inverso: Nginx, Caddy o Tailscale Serve

Un **proxy inverso** es un programa que se pone delante de Fipni. Los navegadores y los agentes hablan
con el proxy, y él pasa sus peticiones. **No te hace falta**: Fipni tiene su propia dirección cifrada
([network.md](network.md)). Un proxy te puede dar un nombre sencillo, como
`https://wiki.example.com`, y un certificado en el que tus ordenadores ya confían, así que los agentes
no necesitan `fipni-cert.pem`.

> ⚠️ **Deja Fipni en una red privada**: en casa, en una oficina o en Tailscale. No dejes que se llegue
> al proxy desde internet, y no uses Tailscale **Funnel**, que hace justo eso.

## 1. Dile a Fipni cuál es el proxy

En las tres guías de abajo, el proxy funciona **en el propio ordenador de Fipni** y llega a Fipni en
`http://127.0.0.1:8765`. Esa parte no va cifrada, pero nunca sale del ordenador. (Un proxy en otro
ordenador: [apartado 5](#5-un-proxy-en-otro-ordenador).)

Pon la dirección del proxy en `trusted_proxies`, en la [página de Ajustes](web.md#ajustes), donde
cuenta al momento, o en `config.json`, y luego reinicia Fipni:

```json
{ "trusted_proxies": ["127.0.0.1"] }
```

| A través del proxy | Sin ponerlo en la lista | En la lista |
|---|---|---|
| MCP | **se rechaza** (`403`) | funciona |
| REST, y `fipni join` | funciona | funciona |
| Página web | funciona, pero todos los navegadores cuentan como una sola dirección y las cookies no son `Secure` | Fipni ve la dirección propia de cada navegador, y las cookies son `Secure` |

**Si entraste a través del proxy antes de ponerlo en la lista**, usa una vez **Cerrar sesión en todos los
dispositivos** y vuelve a entrar: solo una cookie nueva se marca como `Secure`.

**Lo que permites con eso.** `127.0.0.1` es cualquier programa de ese ordenador, no solo el proxy, y
Fipni se fía de lo que diga una dirección de la lista sobre dónde está un navegador
([web.md](web.md#detrás-de-un-proxy-inverso)). Nada entra sin su clave o sin tu contraseña web. Y una
página web que apunte un nombre suyo a tu ordenador sigue sin poder usar MCP: Fipni rechaza lo que una
página web envía ahí, en todas las direcciones y a través de cualquier proxy.

**Dale a Fipni un nombre propio**, como `wiki.example.com`. En una carpeta, como
`example.com/fipni/`, la página web no funciona: sus enlaces empiezan desde arriba del todo. Tus otros
ordenadores tienen que encontrar ese nombre: en el DNS de tu router o de tu red, o en el archivo
`hosts` de cada ordenador.

## 2. Nginx

Necesitas un certificado para el nombre, de donde saques los tuyos. Pon esto en un archivo aparte, como
`/etc/nginx/conf.d/fipni.conf`, con tu nombre y tus archivos, y en lugar de `192.168.1.20` **la dirección
privada de este ordenador** que usarán los demás:

```nginx
server {
    listen 192.168.1.20:443 ssl;
    server_name wiki.example.com;
    ssl_certificate     /etc/ssl/wiki.example.com.crt;
    ssl_certificate_key /etc/ssl/wiki.example.com.key;

    access_log off;
    client_max_body_size 7m;

    location / {
        proxy_pass http://127.0.0.1:8765;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Compruébalo y cárgalo:

```bash
sudo nginx -t
sudo systemctl reload nginx
```

**No quites ninguna de estas líneas.** Nginx no hace nada de esto por sí solo, y las dos cabeceras
`X-Forwarded` las pasaría tal como las escribió el navegador:

- **La dirección en `listen`** deja el proxy en tu red privada. Si ahí solo pone `443`, Nginx responde en
  todas las direcciones que tenga este ordenador, también en una pública. **Si Nginx tiene otros sitios**,
  pon la misma dirección en sus líneas `listen`: ahora Nginx toma todo lo que llega a ella como si fuera
  para uno de los sitios que la nombran, y los otros mostrarían Fipni. Nginx no arranca mientras la
  dirección no esté, como la de Tailscale antes de que Tailscale esté activo.
- **`access_log off`**: un enlace de un solo uso lleva su código en la dirección, y Nginx apunta todas las
  direcciones que le piden. Quien lea ese archivo podría usar un enlace antes que tú.
- **`Host`** pasa el nombre que se pidió. Sin ella, Nginx pone ahí su propio nombre para Fipni, y Fipni
  rechaza el formulario de entrada como si viniera de otra página. Si abres Nginx en un puerto que no sea
  el 443, escribe `$http_host` en lugar de `$host`, que deja fuera el puerto.
- **`X-Forwarded-For`** pasa la dirección del navegador, para el bloqueo de entrada y la lista de
  dispositivos con sesión. Sin ella, un navegador podría decir que tiene cualquier dirección y saltarse el
  bloqueo.
- **`X-Forwarded-Proto`** dice si la conexión del navegador está cifrada.
- **`client_max_body_size`**: Nginx rechaza todo lo que pase de 1 MB (`413`). Una página puede tener 1 MB
  de texto, y ocupa más por el camino.

## 3. Caddy

Caddy pasa por sí solo el nombre y las dos cabeceras `X-Forwarded`, y no apunta lo que le piden salvo que
añadas `log`: aquí no lo pongas. En el `Caddyfile`, con tu nombre y tu dirección privada:

```caddyfile
wiki.example.com {
    bind 192.168.1.20
    reverse_proxy 127.0.0.1:8765
}
```

Solo con esto, Caddy pide un certificado a un servicio público, que normalmente tiene que llegar a tu
Caddy desde internet. **En una red privada, deja que Caddy haga el certificado él mismo:**

```caddyfile
wiki.example.com {
    bind 192.168.1.20
    tls internal
    reverse_proxy 127.0.0.1:8765
}
```

**La línea `bind`** deja el proxy en tu red privada. Sin ella, Caddy responde en todas las direcciones que
tenga este ordenador, también en una pública. Si Caddy tiene otros sitios, necesitan la misma línea para
seguir respondiendo en esa dirección.

Luego cárgalo, por ejemplo con `sudo systemctl reload caddy`. Tus ordenadores no conocen los
certificados propios de Caddy, así que los agentes necesitan el **certificado raíz** de Caddy:
`pki/authorities/local/root.crt`, en la carpeta de datos de Caddy (a menudo
`/var/lib/caddy/.local/share/caddy`). No es secreto, pero tiene que llegar sin cambios. **No copies nunca
el `root.key` que está al lado.** Usa el archivo donde [network.md](network.md) y
[connect.md](connect.md) dicen `fipni-cert.pem`. Quien tenga `root.key` puede hacerse pasar por
cualquier sitio web ante un programa que confíe en este archivo, así que dáselo a los agentes que lo
necesiten, y no a un ordenador entero.

## 4. Tailscale Serve

[Tailscale Serve](https://tailscale.com/kb/1312/serve) es un proxy inverso que forma parte de Tailscale.
Solo llegan a él los dispositivos de tu tailnet, hasta donde lo permitan tus reglas de acceso. Su
certificado es uno en el que todos los ordenadores ya confían, así que los agentes no necesitan ningún
archivo.

En el ordenador de Fipni, con `127.0.0.1` en `trusted_proxies`:

```bash
tailscale serve --bg 8765
```

Muestra la dirección, como `https://COMPUTER.TAILNET.ts.net/`. La primera vez puede pedirte que
actives los certificados HTTPS de tu tailnet. En Linux puede necesitar `sudo`. `--bg` lo deja
encendido, también después de reiniciar.

> ⚠️ **El nombre del ordenador se hace público.** Cada certificado de estos se apunta en una lista
> pública que cualquiera puede leer, con los nombres del ordenador y de la tailnet. Solo los nombres: a
> Fipni sigue sin poder llegarse. Cambia antes el nombre del ordenador si dice demasiado.

Para ver qué se sirve, y para apagarlo:

```bash
tailscale serve status
tailscale serve --https=443 off
```

Si otra cosa usa ya el puerto 443 ahí, elige otro: `tailscale serve --bg --https=8443 8765`. La
dirección acaba entonces en `:8443`.

## 5. Un proxy en otro ordenador

Entonces el proxy no puede usar `127.0.0.1`. Activa la dirección cifrada de Fipni, con un `HOST-NAME` en
`network_names`, y copia `cert.pem` al ordenador del proxy como `fipni-cert.pem`
([network.md](network.md), pasos 1 y 2). En `trusted_proxies`, pon **la dirección del ordenador del
proxy**. MCP funciona ahí también sin eso, porque esta dirección no pregunta por ningún nombre; la
página web sí lo necesita, por lo que dice la tabla de arriba.

En los dos, `192.168.1.20` es ahora una dirección privada del ordenador **del proxy**. **Con Nginx**, usa el
mismo archivo de arriba con esto en lugar de su parte `location`:

```nginx
    location / {
        proxy_pass https://PRIVATE-ADDRESS:8766;
        proxy_ssl_trusted_certificate /etc/ssl/fipni-cert.pem;
        proxy_ssl_verify on;
        proxy_ssl_name HOST-NAME;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
```

**No quites ni `proxy_ssl_verify on` ni `proxy_ssl_name`.** Sin la primera, Nginx no comprueba que está
hablando con Fipni, y no avisa. Sin la segunda busca el número en el certificado, no lo encuentra ahí
como nombre, y responde `502`.

**Con Caddy:**

```caddyfile
wiki.example.com {
    bind 192.168.1.20
    reverse_proxy https://PRIVATE-ADDRESS:8766 {
        header_up Host {hostport}
        transport http {
            tls_trust_pool file /etc/ssl/fipni-cert.pem
        }
    }
}
```

`header_up Host` hace falta aquí: a una dirección cifrada, Caddy le envía esa dirección como nombre.

**Un proxy en un contenedor** es como uno en otro ordenador: ahí dentro, `127.0.0.1` es el propio
contenedor, salvo que comparta la red del ordenador (`--network host`).

## 6. Pruébalo

Desde otro ordenador, sin clave:

```bash
curl -sS -w '  [%{http_code}]\n' https://wiki.example.com/api/v1/pages
```

Si el certificado es del propio Caddy o de una autoridad tuya, añade `--cacert ARCHIVO`. **Va bien si
sale `[401]`** con un mensaje de que falta la clave. Luego conecta el agente a través del proxy, con el
código de `fipni invite`; en los mismos casos lleva `--ca ARCHIVO`:

```bash
fipni connect --url https://wiki.example.com --save ~/bot-name.key
```

La orden que muestra `fipni invite` tiene la dirección del propio Fipni, no la del proxy: usa esta, sin su
`--fingerprint`. Prueba REST y MCP, y muestra la razón de Fipni cuando el proxy no está en `trusted_proxies`. Lo que
muestra para el programa del agente se explica en [connect.md](connect.md#con-una-sola-orden).

Los agentes que hablan MCP se conectan a `https://wiki.example.com/mcp` ([connect.md](connect.md)). Todo
lo que llega por un mismo proxy cuenta como una sola dirección cuando se falla demasiado al unirse
([api.md](api.md)).

| Lo que ves | Causa probable |
|---|---|
| MCP dice `403`, "MCP was asked for as ...". Claude Code solo dice que Fipni rechazó su cabecera `Authorization` con HTTP 403 | La dirección del proxy no está en `trusted_proxies`, o no es la dirección desde la que llega de verdad. La clave está bien |
| MCP dice `403`, "a web page asked for MCP" | La petición lleva una cabecera `Origin`, que los navegadores añaden a lo que envía una página. Solo los agentes pueden usar MCP |
| `413` al guardar una página larga | Falta `client_max_body_size` en Nginx |
| `502` | Fipni no está en marcha, o el proxy no llega a él o no confía en su certificado: mira el registro del proxy. En Fedora y Red Hat, SELinux puede frenar a Nginx: `sudo setsebool -P httpd_can_network_connect 1` |
| Otro sitio del mismo Nginx muestra Fipni, o en el mismo Caddy ya no responde | Necesita la misma dirección en su línea `listen` o `bind` |
| El formulario de entrada se rechaza como si viniera de otra página | Falta la línea `Host`, o hace falta `$http_host` por ser otro puerto |
| Todos los navegadores tienen la misma dirección en la lista de dispositivos | El proxy no está en `trusted_proxies`, o falta la línea `X-Forwarded-For` |

## Probado

El 2026-12-22, con **Nginx 1.30.9 y Caddy 2.11.9** en contenedores de un solo ordenador, con la
configuración que aparece arriba: el proxy en el propio ordenador de Fipni y en otro, en la lista y sin
estar en ella, y Caddy con un certificado propio. A través de cada uno, `fipni join`, REST, MCP y la entrada
web hicieron lo que dice la tabla del apartado 1, y se guardó una página de 1 MB. Se rechazó: MCP a través
de un proxy que no está en la lista, también cuando la petición decía venir de uno que sí está; MCP para una
página web con otro nombre, incluso con clave; y un formulario de entrada de otra página. **Claude Code
2.1.355** usó MCP a través de los dos.

**Todavía sin probar: Tailscale Serve.** Según su código fuente (versiones 1.60 a 1.106), pasa el nombre,
llega desde `127.0.0.1` y escribe él mismo las cabeceras `X-Forwarded`, que es todo lo que Fipni necesita.
