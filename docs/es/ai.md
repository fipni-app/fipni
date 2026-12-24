# El ayudante de IA (opcional)

Fipni puede usar un modelo de IA pequeño para **encontrar páginas por su significado**, no solo
por sus palabras. Una búsqueda de "cómo reinicio la copia de seguridad" puede encontrar entonces
una página llamada "Volver a lanzar la copia nocturna", que no comparte ninguna de esas
palabras. Así es como se acaba escribiendo lo mismo dos veces, y el ayudante hace que sea más
fácil darse cuenta.

Está **desactivado mientras no lo actives**, y todo lo demás en Fipni funciona igual sin él.

## Qué hace

El modelo convierte cada página en un *embedding*: una lista de números que representa de qué
trata el texto. Las páginas que tratan de cosas parecidas reciben números parecidos. Una página
larga se corta en trozos, cada uno con sus propios números, para que **cuente entera**
([más abajo](#páginas-largas)). Fipni guarda los números en su base de datos y los compara. Con el
ayudante activado:

- **La búsqueda** responde una segunda lista junto a la de siempre, `by_meaning`: las páginas
  más cercanas en significado a las palabras buscadas, la más cercana primero, cada una con la
  parte de la página que más se acerca ([api.md](api.md)). Los resultados por palabras son
  exactamente los mismos que sin el ayudante.
- **La página de estado** de la página web ([web.md](web.md)) muestra la parte del ayudante:
  adónde va el texto de las páginas, cuántas páginas cuentan, si el modelo lee lo suficiente de
  una vez y el último fallo. Las **páginas que se parecen** se añaden a las casi copias de la
  comprobación de limpieza, ahí y para los agentes, marcadas por el significado.

Solo informa. Nunca escribe, cambia ni borra una página, y nunca decide nada: qué conservar es
cosa tuya y de los agentes.

## Qué se envía, y adónde

Cuando el ayudante está activado, Fipni envía a la dirección de `ai_url`, y a ninguna otra parte:

- **el texto de cada página en uso**: su título y todo su texto, las páginas largas en trozos.
  Cada página se envía una vez, y de nuevo después de cada cambio;
- **las palabras de cada búsqueda** que tenga palabras;
- **el nombre del modelo**, cuando Fipni arranca, para preguntar cuánto lee el modelo de una vez
  (en `/api/show`, que Ollama responde). Con esa pregunta no va nada de tus páginas.

**Nunca se envía:** el almacén de secretos, las claves y los códigos de invitación de los
agentes, las versiones anteriores de las páginas, la papelera, el registro ni las tareas.

Fipni se niega a guardar una página que parece contener un secreto, como una contraseña o una
clave ([safety.md](safety.md)). Eso detecta muchos descuidos, pero **no puede prometer que no
haya nada privado en una página.** Lee lo que contienen tus páginas antes de activar el
ayudante.

**Adónde va el texto depende de `ai_url`:**

- Una dirección de este ordenador, como `http://127.0.0.1:1234`: el texto **se queda en este
  ordenador**. Es la configuración prevista, más abajo.
- Cualquier otra dirección, incluso otro ordenador de casa: el texto **sale de este
  ordenador**. Fipni lo dice entonces al arrancar y en `fipni setup show` ("Atención: ... no es
  este ordenador").
- Un servicio en internet: **el texto de tus páginas se envía a esa empresa.** Un servicio
  gratuito puede guardar lo que recibe, usarlo para entrenar sus modelos y cambiar sus
  condiciones en cualquier momento. Fipni no tiene ningún ajuste para la clave de un servicio en
  internet, y no se ha probado ninguno.

Fipni envía solo a `ai_url`: no hace caso de los ajustes de proxy y no sigue una redirección a
otra dirección.

## Activarlo

Solo tú lo activas, en los [Ajustes](web.md#ajustes) de la página web, que piden la contraseña web, o
editando `config.json` en la carpeta de datos. `fipni setup` nunca lo hace,
aunque se le pida (`fipni setup apply --ai-url ...` se rechaza), porque la configuración la
ejecuta un agente, y enviar tus páginas a algún sitio es decisión tuya.

1. Arranca el servidor del modelo y carga un modelo de embeddings (la configuración prevista
   está más abajo).
2. Rellena los dos ajustes en la página de Ajustes y guárdalos, o añádelos a `config.json`:

   ```json
   "ai_url": "http://127.0.0.1:1234",
   "ai_model": "text-embedding-nomic-embed-text-v1.5@q8_0"
   ```

   `ai_url` es solo la dirección del servidor: Fipni añade la ruta por su cuenta. Tiene
   que empezar por `http://` o `https://`, sin nombre, contraseña ni ruta. `ai_model` es el
   nombre del modelo exactamente como lo muestra el servidor.
3. Si has editado `config.json`, reinicia Fipni. Lo que guardas en la página de Ajustes cuenta al
   momento.

En una instalación que se ejecuta con su propio usuario ([own-user.md](own-user.md)), el archivo
es del usuario `fipni`. Para editarlo, hazlo como ese usuario y después reinicia
([en un Mac](own-user.md#en-un-mac), [en Windows](own-user.md#en-windows)):

```bash
sudoedit -u fipni /var/lib/fipni/.fipni/config.json
sudo /usr/local/bin/fipni service restart
sudo -u fipni /usr/local/bin/fipni setup show
```

**Cómo sabes que está activado:** **Probar la conexión con la IA**, en la página de Ajustes, dice si el
modelo responde. Las líneas de arranque de Fipni (`sudo journalctl -u fipni -n 30`)
dicen "Ayudante de IA: activado. El texto de las páginas y las palabras de las búsquedas van al
modelo ... en ...", y `fipni setup show` dice lo mismo. Si un ajuste está mal, Fipni no arranca, y
dice cuál. En unos segundos la página de estado muestra páginas que van contando.

## Desactivarlo

Devuelve `ai_url` a su valor inicial en la página de Ajustes, o vacíala en `config.json`
(`"ai_url": ""`) y reinicia Fipni. Las líneas de arranque dicen entonces
"Ayudante de IA: desactivado. Fipni no envía el texto de las páginas a ninguna parte". `ai_model`
puede quedarse como está, listo para la próxima vez.

Los números ya hechos se quedan en la base de datos, sin usarse y sin enviarse a ninguna parte.
Si lo vuelves a activar con el mismo modelo, solo se envían de nuevo las páginas que cambiaron
entretanto; con otro modelo, se envían todas.

## La configuración prevista: LM Studio en este ordenador

Es la configuración con la que se construyó y probó Fipni. Nada sale de este ordenador, y no hay
cuenta ni clave.

- **LM Studio**, con su servidor local en `http://127.0.0.1:1234`, al que solo llega este
  ordenador. LM Studio lo arrancas tú; Fipni no.
- **El modelo** `text-embedding-nomic-embed-text-v1.5@q8_0`, un modelo de embeddings pequeño
  (768 números por página).
- **Su longitud de contexto en 2048 o más**: lo máximo que el modelo lee de una vez, en *tokens*
  (partes de palabras). Fipni hace los trozos de una página para que quepan en 2048. 8192, con lo
  que se probó Fipni, no hace ningún daño. Con menos de 2048, el final de algunos trozos no
  contaría. Para ponerla:

  ```bash
  lms load text-embedding-nomic-embed-text-v1.5@q8_0 --context-length 8192
  lms ps
  ```

  `lms ps` la muestra en CONTEXT. (Se vio que `/api/v0/models` de LM Studio decía 2048 cuando era
  8192: fíate de `lms ps`.) Para que siga así la próxima vez que arranque LM Studio, guárdala
  como valor por defecto del modelo: My Models, el icono del engranaje junto al modelo.

Con los modelos cuyo nombre contiene `nomic-embed-text`, Fipni pone delante del texto las
palabras que el modelo espera: `search_document: ` antes de una página y `search_query: ` antes
de una búsqueda.

Dos cosas que conviene saber de LM Studio:

- **Carga un modelo cada vez** cuando los modelos se cargan a petición. Que Fipni pida el modelo
  de embeddings puede descargar un modelo de chat que hayas cargado de la misma forma.
- **Responde a un nombre de modelo equivocado con el modelo que tenga cargado.** Fipni comprueba
  el nombre en cada respuesta y rechaza los números de cualquier otro modelo, así que nunca se
  mezclan números de dos modelos. La página de estado muestra entonces el fallo.

**Ollama** también sirve: se probó con su `nomic-embed-text`, que lee 2048 tokens de una vez. Los
ajustes son entonces `"ai_url": "http://127.0.0.1:11434"` y `"ai_model": "nomic-embed-text"`.

## Páginas largas

**Una página cuenta entera, por larga que sea.** Un modelo solo lee una cantidad de texto de una
vez, y corta el resto sin avisar. Por eso Fipni corta una página larga en trozos (*chunks*) y envía
cada uno por separado. Cada trozo recibe sus propios números.

- **Un trozo tiene como mucho 4.000 caracteres**, y una página que cabe en eso se envía entera. Los
  trozos son más pequeños cuando el texto le cuesta más tokens al modelo, como los registros, los
  códigos y el chino, para que quepan en 2048 tokens. Fipni calcula los tokens de forma
  aproximada. El cálculo se midió con `nomic-embed-text`; no es una promesa para cualquier texto
  ni para otro modelo.
- **Fipni corta en un encabezado** cuando hay uno lo bastante avanzado; si no, entre dos párrafos; y
  dentro de un párrafo solo cuando el propio párrafo es demasiado largo.
- **Cada trozo dice de dónde es:** se envía con el título de la página, su encabezado más cercano y
  los últimos 200 a 400 caracteres de antes, para que no se pierda lo que queda cortado en dos.

**La búsqueda por significado** compara las palabras con todos los trozos. Una página aparece una
sola vez, tan cercana como su trozo más cercano, con el encabezado más cercano de ese trozo y cómo
empieza. Lo que buscas puede venir más adelante en el trozo, incluso bajo otro encabezado, así que
lee la página.

**¿Lee el modelo lo suficiente?** Ollama le dice a Fipni cuánto lee su modelo de una vez, y la página
de estado dice si es suficiente para un trozo entero, con un aviso si no lo es. Otros servidores,
entre ellos LM Studio, no lo dicen; la página de estado da entonces el número de caracteres
*enviados*, porque Fipni no puede saber cuántos leyó el modelo. Fipni lo pregunta al arrancar, así
que reinícialo después de cambiar los ajustes del modelo.

**La búsqueda por palabras** lo encuentra todo, hasta el final de cada página, con el ayudante
activado o no.

Los números de cada trozo ocupan unos 3 KB en la base de datos, y en cada copia de seguridad.

## Páginas que se parecen (0,9)

La [comprobación de limpieza](tidy.md) (en la página de estado, con `fipni tidy` y para los agentes) añade
a sus casi copias los pares de páginas cuya *similitud* es **0,9 o más**, marcados por el
significado, los más parecidos primero, como mucho 50. La similitud va de -1 a 1; cuanto más alta, más cercano el
significado. No es un porcentaje.

El 0,9 se midió con el modelo de arriba, con páginas inventadas:

| Dos páginas que son... | Similitud |
|---|---|
| casi una copia, con una línea añadida | 0,976 |
| casi una copia, con otras palabras | 0,969 |
| el mismo dato dicho de otra forma | 0,791 |
| dos decisiones de la misma plantilla, sobre cosas distintas | 0,782 |
| del mismo tema, con contenido distinto | 0,654 |
| sin relación | 0,474 |

Las páginas largas se comparan trozo a trozo: cada trozo con el más cercano de la otra página, en
los dos sentidos, y la similitud es el menor de los dos resultados. Con la documentación del propio
Fipni, dos páginas largas distintas dieron como mucho 0,89, y las copias editadas 0,90 o más, salvo
una pareja: una copia sin la mitad del texto y otra sin uno de cada cinco párrafos.

Así que 0,9 detecta **casi copias**: lo más probable, la misma página escrita dos veces. El
mismo dato dicho de otra forma no puntúa más que dos páginas que solo comparten plantilla, así
que esas **no aparecen**; búscalas con la búsqueda por significado. El 0,9 se midió para este
modelo: otro modelo da otros números y habría que medirlo de nuevo.

## Cuando el modelo no está

El ayudante nunca estorba. Las páginas se guardan primero y se envían al modelo después, en
segundo plano, así que con LM Studio cerrado, lento o dando errores:

- escribir y buscar por palabras funcionan como siempre;
- la búsqueda responde sus resultados por palabras, con una nota (`meaning_note`) que dice que
  la búsqueda por significado no se hizo; Fipni la espera como mucho 10 segundos;
- la página de estado muestra el último fallo, y Fipni lo vuelve a intentar cada 30 segundos.
  Las páginas escritas entretanto se envían en cuanto el modelo vuelve a responder.

**Una página que el modelo rechaza no retiene a las demás.** Las páginas van al modelo en
tandas. Si el modelo responde a una tanda con un error, Fipni vuelve a enviar sus páginas de una
en una. Una página rechazada mientras las demás pasan se nombra en los mensajes de Fipni
(`sudo journalctl -u fipni`: "AI helper: page not sent; it waits until it changes", con su
ruta; no en el registro) y se deja fuera hasta que su
texto cambie o Fipni vuelva a arrancar; hasta entonces cuenta como pendiente en la página de
estado. Si cada página falla también sola, el modelo no funciona en absoluto: no se deja fuera
ninguna página, y el fallo se ve como arriba. Si el servidor del modelo no responde en absoluto,
las páginas no se envían de una en una.

La primera petición después de arrancar LM Studio puede tardar mientras carga el modelo.

## Volver a una versión anterior de Fipni

La versión de Fipni con el ayudante añade una tabla a la base de datos (la migración 15), **lo
actives o no**. Desactivar el ayudante no es volver atrás: Fipni sin él funciona igual con la
tabla ahí.

Para volver a una versión anterior al ayudante, necesitas la copia de la base de datos que Fipni hace
antes de cambiarla, **`fipni.db.before-upgrade-from-14`** en la carpeta de datos. Guarda el
programa anterior antes de actualizar, y después sigue
[backups.md](backups.md#volver-a-una-versión-anterior-de-fipni): para Fipni, copia la carpeta de
datos entera a un sitio seguro, aparta `fipni.db`, `fipni.db-wal` y `fipni.db-shm`, copia
`fipni.db.before-upgrade-from-14` a `fipni.db`, vuelve a poner el programa anterior y arráncalo.
Haz también una copia de seguridad justo antes de actualizar: si se editaron páginas después de la
actualización, la vuelta atrás es esa. backups.md dice por qué, y qué vuelve sin avisar, como una
clave que retiraste desde entonces.

**La versión que cuenta las páginas enteras** cambia esa tabla y añade otra (la migración 18), con el
ayudante activado o no. Los números hechos antes representaban solo el principio de cada página, así
que se borran: con el ayudante activado, Fipni vuelve a enviar todas las páginas por su cuenta
después de actualizar, y la búsqueda por significado deja fuera las que aún esperan, y lo dice. Para
volver a la versión anterior a esa, los pasos son los mismos con la copia
**`fipni.db.before-upgrade-from-17`**.
