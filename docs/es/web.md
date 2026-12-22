# La página web

Fipni tiene una página web sencilla para personas: verla **solo muestra, y nunca cambia nada**.
Las excepciones son **Descartar** en la página de estado, que oculta un aviso de limpieza que has
mirado, y **Reanudar** allí mismo, que deja volver a los agentes en pausa, **Cerrar sesión**, que
termina la sesión de ese navegador, los dos botones de **Dispositivos con sesión**, que cierran la
sesión de un navegador o de todos, y el botón de **tema**, que recuerda un aspecto claro u oscuro,
y la [página de **Ajustes**](#ajustes). No carga nada de internet, y habla el idioma con el que se
inició Fipni (`FIPNI_LANG`).
Su pie de página enlaza al código fuente de Fipni, como pide la licencia (consulta
[LICENSE](../../LICENSE)); el enlace solo lleva allí al pulsarlo.

En una pantalla ancha, la lista de carpetas está a la izquierda y la página que se lee, a la
derecha, con la ruta, la búsqueda, el botón de tema y Cerrar sesión arriba. En una pantalla
estrecha, la lista de carpetas se pliega en un **Menú**. Si no se ha elegido un tema, la
página sigue el ajuste claro u oscuro del navegador.

## Qué muestra

- **Páginas:** recorre las carpetas y lee cada página como texto con formato (el Markdown de
  GitHub), con su dueño, sus etiquetas, sus fuentes y quién la guardó y cuándo. Los enlaces
  entre páginas se quedan dentro de la página web; una página a la que se llega por una ruta
  antigua dice que se movió. Una página que
  [se sustituyó](knowledge.md#cuando-algo-ya-no-vale) dice desde cuándo, con un enlace a la más
  nueva. Una página de una carpeta compartida
  ([safety.md](safety.md#compartir-una-carpeta-entre-agentes)) dice qué carpeta es y las ediciones
  de qué agentes no te esperan; una versión anterior no lo dice. El HTML o los scripts escritos en una página nunca se muestran ni
  se ejecutan: se dejan fuera.
- **Historial:** para cada página, todas las versiones con quién la guardó, cuándo y por qué
  (una aprobación, un deshacer, un movimiento, la papelera), y cada versión anterior para
  leerla.
- **Estado:** qué está en pausa, si hay algo: Fipni, por el interruptor de emergencia, o un agente, por
  el freno de cambios ([safety.md](safety.md#cuando-algo-va-mal-el-interruptor-de-emergencia)), desde
  cuándo y por quién, cada uno con un botón **Reanudar** que pide la contraseña web, como los
  [Ajustes](#ajustes) importantes (termina la pausa que viste, no una que empezó después de abrir la página);
  la última comprobación (se hace cada vez que Fipni arranca, con cada copia de seguridad y con `fipni check`);
  la última copia de seguridad y, si falló, la última buena; cuántas líneas tiene el registro de
  actividad; los intentos recientes de entrar en la página web (los 50 últimos que funcionaron y
  los 50 últimos que no, así que una avalancha de fallidos no oculta ninguna entrada: cuándo, el
  nombre, la dirección, cómo, y si entró, si el nombre o la contraseña eran incorrectos, o si el
  bloqueo lo rechazó; un nombre que no es el de la página web sale como "(otro nombre)", nunca
  como se escribió, porque podría ser una contraseña escrita en la casilla equivocada); los
  enlaces que no llevan a ninguna página: cuántos hay en total, cuántos hay en las
  páginas de cada carpeta de arriba,
  y como mucho 50 de los enlaces, con cuántos no se muestran. La carpeta que menos tiene va
  primero, así que un enlace que alguien rompió a mano aparece antes que los muchos que puede
  traer una importación. Dice
  "todavía no hay ninguna registrada" en vez de "todo va bien" cuando
  Fipni no tiene registro. Después, la **comprobación de limpieza**: páginas huérfanas (ninguna
  otra página enlaza a ellas; una carpeta en la que la mayoría lo son es una fila), casi copias, tareas paradas, fuentes comprobadas por última vez
  hace más de `source_max_age_days` días (180 salvo que lo cambies; las fuentes sin fecha no
  cuentan), citas que no están en la página que nombran, datos escritos dos veces y líneas en 5 páginas o más (probablemente texto
  repetido), como mucho 50 de cada, cada uno con un código. Para
  ocultar un aviso que has mirado y está bien, usa **Descartar** en esa fila, o ejecuta
  `fipni tidy dismiss CÓDIGO` en este ordenador, como el usuario con el que funciona Fipni;
  la página dice cuántos están ocultos. Verla sigue sin cambiar nada.
  Después, el ayudante de IA: desactivado, o adónde va el texto de las páginas; cuántas
  páginas cuentan en la búsqueda por significado y cuántas esperan; si el modelo lee lo
  suficiente de una vez para que una página larga cuente entera ([ai.md](ai.md#páginas-largas)); y
  lo enviado desde que Fipni arrancó, con el último fallo.
  Con el ayudante activado, los pares de páginas que se parecen (una similitud de
  0,9 o más) están entre las casi copias, marcados por el significado. Solo los muestra: qué
  conservar lo decidís tú y los agentes. Más en [tidy.md](tidy.md).
- **Buscar:** un recuadro en la barra de arriba encuentra páginas por palabras, la misma búsqueda
  que usan los agentes. Primero van las coincidencias, cada una con un enlace, la ruta y un
  fragmento con las palabras encontradas resaltadas; una página que se sustituyó lo dice. Con
  el ayudante de IA activado, sigue una sección **Por el significado**, con páginas cercanas por
  el significado aunque no compartan ninguna de las palabras; si no se puede preguntar al
  ayudante, la sección lo dice. Buscar solo lee.
- **Contador de tokens:** en los últimos 30 días, cuántos caracteres envió cada agente a Fipni
  y cuántos recibió, por día y en total, con una estimación en tokens (unos cuatro caracteres
  cada uno). Fipni solo ve su propio tráfico: esto es lo que Fipni le cuesta a un agente, no
  todo lo que usa el agente. Para un agente con MCP cuenta también lo que envía el propio MCP (la
  lista de herramientas, y cada respuesta dos veces), así que puede parecer mucho más pesado que
  un agente con REST: la página lo dice, y [api.md](api.md) explica por qué.

La papelera no está en la página web; los agentes la tienen.

## Entrar

Hay dos formas de entrar: un enlace de un solo uso, y un nombre y una contraseña.

### Un enlace de un solo uso

En el ordenador de Fipni, con el usuario con el que funciona Fipni:

```bash
sudo -u fipni /usr/local/bin/fipni web
```

(Si tus datos no están en el sitio habitual, añade `--data CARPETA`; en una instalación de
prueba que funciona con tu usuario, basta con `fipni web`.) Muestra un enlace. **Cada enlace
sirve una vez, durante 10 minutos**, y deja ese navegador con la sesión abierta **30 días**.
Después, vuelve a ejecutar `fipni web`. Trata un enlace como una contraseña hasta que lo hayas
abierto. Fipni tiene que estar en marcha: mientras está parado, `fipni web` no crea ningún enlace,
porque otro programa podría estar respondiendo en su dirección.

Si Fipni tiene también una dirección de red ([network.md](network.md)), `fipni web` muestra un
segundo enlace para ella, para abrirlo desde otro ordenador. La primera vez, el navegador avisa
del certificado propio de Fipni; es lo esperado.

El enlace funciona siempre, haya contraseña o no: es la forma de volver a entrar si olvidas la
contraseña.

### Un nombre y una contraseña

Para elegir el nombre y la contraseña de la página web, en el ordenador de Fipni, con el usuario
con el que funciona Fipni:

```bash
sudo -u fipni /usr/local/bin/fipni web password --user admin
```

(Pon el nombre que quieras en lugar de `admin`.) Pide la contraseña dos veces, de al menos 10 caracteres (como mucho 256), y no la muestra al
escribirla. Un script puede enviarla en una línea a la entrada estándar, sin espacios antes ni
después. Vuelve a ejecutarlo para cambiar la contraseña; sin `--user` conserva el nombre. **Poner
o cambiar la contraseña cierra la sesión en todos los navegadores**, así que una contraseña que se
haya filtrado deja de servir a quien la usara, y anula todos los enlaces de un solo uso que aún no
se hayan abierto. Fipni sigue funcionando mientras lo haces. Solo se guarda una huella Argon2id de
la contraseña, en la base de datos de Fipni: una huella lenta que además necesita mucha memoria,
para que adivinarla a partir de una copia de la base de datos sea lento. La contraseña nunca se
muestra, ni se registra, ni se envía a los agentes, ni va en una exportación. Ponerla
(`web_password_set`) y cambiarla (`web_password_changed`) quedan en el registro de actividad, sin
el nombre.

### La primera configuración

Hasta que se pone una contraseña, hay también una página de configuración, `/web/setup`, que
también necesita un enlace de un solo uso. **Cuando arrancas `fipni serve` en una terminal**,
muestra ese enlace: ábrelo antes de una hora, elige un nombre y una contraseña (dos veces), y
entras. Un enlace de `fipni web` también la abre mientras no hay contraseña: `fipni web` muestra
entonces los dos enlaces, con el mismo código, y solo sirve uno de los dos.

**Cuando Fipni funciona como servicio**, lo que escribe va al registro del sistema, que un agente
que funcione como tú podría leer; un agente que encontrara allí un enlace de configuración podría
poner la contraseña antes que tú. Así que un servicio solo dice que no hay contraseña, y cómo
ponerla: `fipni web password`, o `fipni web` para un enlace. Una vez puesta la contraseña, la
página de configuración desaparece para siempre, sea cual sea el enlace, los demás enlaces
creados antes dejan de servir y se cierra la sesión en todos los demás navegadores: cambia la
contraseña con `fipni web password` o en la [página de ajustes](#ajustes).

**Lo mejor es ejecutar `fipni web password` antes de abrir el primer enlace.** Mientras no hay
contraseña, un navegador que entró con un enlace no la necesita durante 10 minutos, tampoco para
elegir la primera. Con la contraseña ya puesta no existe ese rato, y un programa que hubiera copiado
la sesión de tu navegador no podría aprovecharlo.

### La página de entrada

Con una contraseña puesta, abre `/web/login` en la dirección de Fipni
(`http://127.0.0.1:8765/web/login` en este ordenador) y guárdala en marcadores. Escribe el
nombre y la contraseña. La sesión sigue abierta **30 días**, o hasta que la cierres.

**Cinco intentos fallidos en 15 minutos bloquean la entrada durante 15 minutos**: desde esa
dirección, y con ese nombre, venga de la dirección que venga. Mientras dura, incluso la
contraseña correcta se rechaza, sin comprobarla. Eso impide que alguien adivine la contraseña.
También quiere decir que cualquiera que llegue a la página de entrada puede dejarte fuera un
rato: entonces usa un enlace de `fipni web`, que el bloqueo nunca para. La cuenta se lleva en
memoria, así que reiniciar Fipni la borra. Además, diez intentos fallidos en un minuto desde una
dirección hacen esperar un minuto a esa dirección, y cien entre todas las direcciones hacen
esperar a todos. Los enlaces se cuentan aparte, así que el tuyo funciona también entonces.

**¿Olvidaste la contraseña?** En el ordenador de Fipni, vuelve a ejecutar `fipni web password`
para elegir otra, o `fipni web` para un enlace. La página de entrada también lo dice.

El formulario está protegido como el resto de la página web: solo acepta un POST de este sitio,
y lleva un código que también está en una cookie que solo recibe la página de entrada
(`fipni_login`), así que otro sitio no puede enviarlo por ti. Un nombre incorrecto tarda en
rechazarse lo mismo que una contraseña incorrecta, así que el tiempo no dice cuál falló.

## Por qué funciona así

Algunos agentes pueden ejecutar comandos como tu propio usuario. Si la página web no
necesitara entrar, cualquiera de ellos podría leer todas las páginas a través de ella, sin
clave, saltándose los permisos de su clave, después de que se revocara su clave o con el
interruptor de emergencia activado, y no quedaría nada en el registro. Un enlace necesita los
datos de Fipni, que solo puede abrir el usuario de Fipni ([own-user.md](own-user.md)), así que
los agentes no pueden crear uno. Lo mismo pasa con poner la contraseña. **La contraseña es la
única forma de entrar que un agente podría llegar a saber**: guárdala en un gestor de contraseñas
o en tu navegador, nunca en un archivo o un chat que un agente pueda leer. La clave de un agente
nunca abre la página web.

Crear un enlace (`web_link`), entrar (`web_login`, con cómo: `link` o `password`), la
primera configuración (`web_setup`), cerrar la sesión (`web_logout`), cerrar la de un
dispositivo (`web_session_ended`) y la de todos (`web_logout_all`) quedan en el registro de
actividad (`fipni log`). Solo se guardan huellas de los enlaces y de las
sesiones, igual que de las claves de los agentes.

La sesión es una cookie que los scripts no pueden leer, que las peticiones de otros sitios no
llevan, que solo se envía a direcciones bajo `/web/` y, por la dirección cifrada, nunca sin
cifrado. **Los navegadores no distinguen puertos en las cookies:** otro servidor web en el mismo
ordenador también recibe la sesión cuando abres una de sus páginas bajo `/web/`, y podría leer
todas las páginas con ella hasta que termine (a los 30 días, al cerrar la sesión o al restaurar). Así que, en un
navegador con la sesión de Fipni abierta, no abras bajo `/web/` páginas de otro servidor web
local. Un enlace incorrecto se rechaza. Tras diez enlaces incorrectos en un minuto desde una
misma dirección, incluso uno bueno desde allí tiene que esperar un minuto; tras cien entre todas
las direcciones, esperan todos. Qué cuenta como dirección está en [api.md](api.md), en "Los
intentos fallidos de unirse"; los enlaces incorrectos, las contraseñas incorrectas y los intentos
fallidos de unirse se cuentan por separado.

Una restauración ([backups.md](backups.md#restaurar)) anula todos los enlaces, cierra todas
las sesiones de los navegadores y borra la contraseña web, igual que anula todas las claves de
los agentes: una copia antigua no debe devolver una contraseña que cambiaste después. Luego
vuelve a ejecutar `fipni web`, y `fipni web password --user NOMBRE` para volver a poner una
contraseña. Una copia de seguridad guarda la huella de la contraseña, igual que guarda las
huellas de las claves de los agentes.

**Cerrar sesión** en la barra de arriba termina al momento la sesión de ese navegador: se borra la
cookie, y reutilizarla ya no abre la página. Es un POST con la misma comprobación CSRF que
Descartar. Para volver, entra en la página de entrada, o ejecuta `fipni web` y abre el enlace nuevo.

El botón de **tema** en la barra de arriba cambia entre un aspecto claro y uno oscuro. La
elección es una cookie que los scripts no pueden leer. Es un POST con la misma comprobación
CSRF que Cerrar sesión, y solo devuelve el navegador a una ruta de este sitio.

## Dispositivos con sesión

**Dispositivos con sesión**, en el menú, muestra todos los navegadores con la sesión abierta
ahora: lo que dice ser (como "Firefox en Linux"), su dirección, cómo entró (enlace de un solo
uso, contraseña o página de configuración), cuándo entró, cuándo se vio por última vez (se guarda
como mucho una vez por minuto) y cuándo termina su sesión. El tuyo lleva la marca "este
dispositivo". Un navegador puede decir que es cualquier cosa, así que esto solo te ayuda a
distinguir tus dispositivos. Un navegador que vuelve a entrar aparece una sola vez: su sesión
anterior termina. Las sesiones de antes de que existiera esta lista muestran "-" en lo que no se
guardaba.

**Cerrar sesión** en una fila termina al momento la sesión de ese navegador; en tu propia fila es
lo mismo que Cerrar sesión en la barra de arriba. **Cerrar sesión en todos los dispositivos**
termina todas las sesiones, también la tuya, y anula todos los enlaces de un solo uso que aún no
se hayan abierto. Las dos son un POST con la misma comprobación CSRF
que Cerrar sesión. Si encuentras un navegador que no conoces, cierra su sesión y cambia la
contraseña en la [página de Ajustes](#ajustes) o con `fipni web password`: las dos cierran también la
sesión en todos los demás navegadores.

## Ajustes

**Ajustes**, en el menú, muestra todos los ajustes de `config.json` con palabras sencillas, con su
nombre en ese archivo al lado. Un ajuste que no tiene su valor inicial lleva la marca **Distinto del
valor inicial**, con ese valor y un botón **Volver al valor inicial**. Un cambio se guarda en
`config.json` y **cuenta al momento, sin reiniciar**; lo demás que haya en ese archivo queda como
está. Si un ajuste está dos veces, por ejemplo una con mayúsculas, no se guarda nada hasta que quites
una. Si el archivo no se puede escribir, no cambia nada.

**Tres ajustes se guardan con un clic:** el aviso de carpetas profundas, y cuándo una fuente es
antigua y una tarea está parada. **Los demás piden la contraseña web cada vez**, también para volver a
su valor inicial: qué espera tu aprobación, el interruptor de emergencia, el freno de cambios, las
copias de seguridad, el ayudante de IA y los proxies de confianza. Otro programa de tu ordenador
podría copiar la sesión de tu navegador; la contraseña no la sabe. Las contraseñas incorrectas se
cuentan junto con las de la página de entrada, con el mismo bloqueo, y salen en la página de estado.
Mientras no hay contraseña, un navegador que entró con un enlace de un solo uso puede guardar estos
ajustes durante los 10 minutos después de abrir el enlace; más tarde, pon una contraseña o abre un
enlace nuevo.

**Cuatro ajustes solo se muestran:** `listen`, `network_listen`, `network_names` y `backup_dir`. Un
error en uno de ellos podría dejar sin conexión esta página y a todos los agentes, o dejarte sin
copias de seguridad. Cámbialos en `config.json` y reinicia Fipni.

Si editas `config.json` a mano, o lo hace `fipni setup apply`, mientras Fipni está en marcha, eso
cuenta desde el próximo arranque; hasta entonces la página muestra los dos valores. Si el archivo
tiene un error, la página lo dice y no guarda nada encima.

**Contraseña web**, al final, cambia el nombre y la contraseña de la página de entrada. Pide la
contraseña actual y la nueva dos veces. Este navegador sigue con su sesión; en todos los demás se
cierra, y los enlaces de un solo uso que no se hayan abierto dejan de servir, igual que con
`fipni web password`. Si olvidaste la contraseña, usa ese comando. Si no hay contraseña, un navegador
recién entrado con un enlace de un solo uso puede elegir aquí la primera.

**Hacer una copia ahora** y **Descargar el ZIP** están en Copias de seguridad. El primero hace una
copia en el momento, como `fipni backup` ([backups.md](backups.md)). El segundo envía a tu navegador la
última copia de la carpeta de copias, y cada descarga queda en el registro de actividad
(`backup_downloaded`). Antes se comprueba entera, y si está dañada no se envía; un archivo con fecha
futura no cuenta como la última. **Los dos piden la contraseña web.** El archivo que se envía contiene todas las
páginas con todas sus versiones, y la papelera. Y Fipni nunca borra por sí solo una copia hecha así, de
modo que un programa que hubiera copiado la sesión de tu navegador podría, si no, llenar el disco.

**Probar la conexión con la IA**, en Ayudante de IA, hace una pregunta al modelo guardado en la
dirección guardada, igual que una búsqueda, y dice cuánto ha tardado la respuesta o qué ha fallado.
Envía una frase fija, nada del texto de tus páginas.

Los agentes no tienen forma de llegar a esta página: una clave nunca la abre, y ninguna llamada REST
o MCP cambia un ajuste. El registro de actividad recibe los nombres de los ajustes que cambiaron
(`settings_changed`), nunca sus valores. Fipni no guarda ninguna clave ni contraseña en sus ajustes,
así que no hay ninguna que mostrar.

## Detrás de un proxy inverso

Si pones un proxy inverso (como Caddy o nginx) delante de Fipni, todos los navegadores parecen
venir de la dirección del proxy. Para que Fipni vea la dirección propia de cada navegador, para
el bloqueo de entrada y la lista de dispositivos con sesión, pon la dirección del propio proxy en
`trusted_proxies`, en la [página de Ajustes](#ajustes) o en `config.json`:

```json
{ "trusted_proxies": ["127.0.0.1"] }
```

Solo una petición que llega directamente de un proxy de la lista puede decir qué navegador trae,
en `X-Forwarded-For` (leída desde la derecha, la primera dirección que no es un proxy de la
lista) o `X-Real-IP`. Desde cualquier otro sitio esas cabeceras se ignoran, así que un navegador
no puede decir que tiene otra dirección para saltarse el bloqueo. La lista está vacía si no la
pones tú, y `fipni setup` nunca la cambia. Una entrada puede ser un rango, como `10.0.0.8/30`,
pero pon solo proxies que manejes tú, **la dirección del propio proxy y no toda tu red**: cualquier
programa o navegador en una dirección de la lista podría decir que es cualquier otro. Un rango con
todas las direcciones que existen, `0.0.0.0/0` o `::/0`, se rechaza.

**Cuando el proxy habla HTTPS con tu navegador**, también tiene que decirlo, en
`X-Forwarded-Proto: https`. De un proxy de la lista, y solo de uno de la lista, Fipni marca
entonces sus cookies como `Secure`, así que el navegador nunca las envía sin cifrado, y solo acepta
un formulario de la página `https`. Si la cabecera trae varios valores, cuenta el último. **El proxy
tiene que escribir esta cabecera él mismo, encima de lo que haya enviado el navegador, y no pasar
nunca la del navegador**: Fipni se fía de lo que dice el proxy. Caddy lo hace por sí solo, y las
líneas para nginx de abajo también.

**Con nginx**, añade estas tres líneas junto a `proxy_pass`:

```nginx
proxy_set_header Host $host;
proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
proxy_set_header X-Forwarded-Proto $scheme;
```

Sin la primera, nginx pone su propio nombre para Fipni en lugar de la dirección que pidió tu
navegador, y Fipni rechaza el formulario de entrada como si viniera de otra página. Si abres nginx
en un puerto que no sea el 80 o el 443, escribe `$http_host` en lugar de `$host`, que deja fuera
el puerto. La segunda pasa la dirección del navegador, y la tercera, si su conexión está cifrada;
nginx no hace ninguna de las dos cosas por sí solo.
