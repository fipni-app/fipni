# Secretos

Una contraseña, clave o token no debe estar en una página: las páginas están en todas las
copias de seguridad, en la búsqueda y en los chats de los agentes que las leen. Fipni guarda los
secretos aparte, **cifrados**, y solo entrega un valor al agente que lo guardó y a los agentes
que tú permitas.

> ⚠️ Como las aprobaciones, esto solo significa algo cuando los agentes no pueden actuar como
> el usuario de Fipni. Configura antes Fipni con su propio usuario: [own-user.md](own-user.md).
> Ahí, cada comando de abajo se escribe como `sudo -u fipni /usr/local/bin/fipni ...`
> ([en un Mac](own-user.md#en-un-mac), [en Windows](own-user.md#en-windows)).

## Cómo funciona, en resumen

- **Cifrado** significa cifrado con [age](https://age-encryption.org), una herramienta de
  cifrado pequeña y muy revisada que va dentro de Fipni. Fipni no se inventa ningún cifrado
  propio.
- El valor de cada secreto se cifra para: el agente que lo creó, los agentes que permitiste y
  **tu clave de recuperación**. Cualquiera de ellos puede descifrarlo; nadie más.
- Fipni crea para cada agente su propia clave para esto (una *identidad* de age) y la guarda en
  la base de datos, a su vez cifrada con la **clave de desbloqueo** de Fipni: un archivo,
  `secrets.key`, en la carpeta de datos, que solo puede leer el usuario de Fipni y que **nunca
  va en una copia de seguridad**.
- Cuando un agente lee un valor, Fipni comprueba primero las reglas y luego descifra **solo con
  la clave de ese agente**. Así la regla se cumple dos veces: un error al comprobar aún no
  puede descifrar un valor que nunca se cifró para ese agente.
- Fipni desbloquea por sí mismo, así que puede reiniciarse solo. Los valores nunca se anotan en
  el registro; cada lectura sí (por nombre).

## Configurar, una vez

```bash
fipni secrets init
```

Esto crea la clave de desbloqueo y **tu clave de recuperación, que se muestra esta única
vez**. Fipni solo guarda la mitad pública de la clave de recuperación.

**Guarda ahora la clave de recuperación**, en un sitio donde Fipni no escribe y los agentes no
pueden leer: un gestor de contraseñas, o en papel. No la dejes en un archivo de este ordenador:
un agente que ejecute comandos como tú podría leerla. Solo la necesitas si se pierde la carpeta
de datos y restauras una copia de seguridad.

`fipni secrets` muestra los secretos (solo los nombres) y dice si están configurados,
desbloqueados o bloqueados. `fipni serve` dice lo mismo al arrancar.

## Lo que pueden hacer los agentes

| Herramienta (MCP) | REST | Qué hace |
|---|---|---|
| `list_secrets` | `GET /api/v1/secrets` | Los nombres, quién creó cada uno y si *tú* puedes leerlo. Nunca los valores |
| `create_secret` | `POST /api/v1/secrets` | Guarda un secreto nuevo. Los nombres son como `GITHUB_TOKEN` |
| `read_secret` | `GET /api/v1/secrets/NAME` | El valor, si lo creaste tú o una persona te lo permitió |
| `change_secret` | `PUT /api/v1/secrets/NAME` | Pide cambiar el valor de uno que creaste: **siempre te espera a ti** |
| `ask_secret_access` | `POST /api/v1/secrets/NAME/access` | Pide leer uno que creó otro agente: **siempre te espera a ti** |

Cada una necesita un permiso en la clave del agente (consulta [Permisos](#permisos-de-las-claves)
más abajo). Un valor que lee un agente queda después en su chat: Fipni les dice a los agentes que
lo usen para la tarea y no lo repitan nunca, pero no puede obligarlos.

## Responder a la solicitud de un agente

Como con los cambios de páginas ([safety.md](safety.md)), el agente recibe un número de
solicitud para dártelo:

```bash
fipni approvals           # lo pendiente
fipni show 12             # qué pide la solicitud 12; un valor nuevo nunca se muestra, solo su tamaño
fipni approve 12          # la muestra igual, y luego pregunta s/N; o: fipni deny 12
```

**Aprobar una solicitud de un secreto la lleva a cabo al momento**: el valor se descifra en
memoria, se vuelve a cifrar para la nueva lista de lectores (o se cifra el valor nuevo) y se
guarda, sin mostrarse. El agente no tiene nada que aplicar. Si el secreto cambió desde que el
agente lo pidió, se rechaza la aprobación: recházala, y el agente podrá volver a pedirlo.

Cambiar un secreto, o quién puede leerlo, **siempre** te necesita a ti, diga lo que diga
`approval_for`.

## Tus propios comandos

```bash
fipni secrets grant NAME AGENT      # deja que un agente lea un secreto
fipni secrets ungrant NAME AGENT    # lo impide, desde ahora
fipni secrets auto-grant AGENT      # deja que un agente lea cada secreto que se cree desde ahora
fipni secrets auto-ungrant AGENT    # lo impide, para los que se creen desde ahora
fipni secrets allow-run NAME        # permite que fipni run entregue un secreto a programas; antes pregunta
fipni secrets remove NAME           # borra un secreto
fipni run --secret NAME -- COMMAND  # inicia COMMAND con el valor en $NAME
```

- **`ungrant`** vuelve a cifrar el valor sin ese agente. **Lo que ya leyó, puede seguir
  sabiéndolo.** Si importa, cambia el secreto en su origen (la web o el servicio que lo dio) y
  guarda después el valor nuevo.
- **`auto-grant`** es para un agente al que confías todo lo nuevo: mira
  [más abajo](#acceso-automático-a-los-secretos-nuevos).
- **`remove`** también cancela las solicitudes sobre ese secreto que siguen esperando, y dice
  sus números. Un secreto que se cree después con el mismo nombre es otro: aprobar una
  solicitud antigua sobre el borrado se rechaza.
- **`fipni run`** inicia un programa con cada secreto en una variable de entorno del mismo
  nombre, por ejemplo `fipni run --secret GITHUB_TOKEN -- /usr/local/bin/deploy`. El valor
  nunca aparece en la pantalla, en un registro ni en el chat de un agente. El código de salida
  del programa se devuelve tal cual. Cada uso queda anotado, solo con el nombre del programa.
  **El programa se ejecuta como el usuario que ejecuta `fipni`:** con su propio usuario, ese es
  `fipni`, no tú. Solo ese usuario y el administrador pueden leer el entorno de un programa.
  Como el programa se ejecuta como ese usuario, `fipni run` tiene cuidado con dos cosas.
- **Qué secretos: solo los que hayas permitido, con `fipni secrets allow-run NAME`.** Un
  secreto llega a un programa con su propio nombre, y ese nombre lo elige el agente que puede
  crear secretos. Por eso cada secreto se permite una vez antes de que `fipni run` lo entregue.
  `allow-run` muestra quién creó el secreto y cuándo cambió por última vez, y después
  pregunta; solo `s` lo permite, y ninguna opción se salta la pregunta. Escribe tú la
  respuesta, cuando hayas leído lo que muestra: un comando que envía la respuesta por ti
  (`echo s | fipni secrets allow-run ...`) se salta esa lectura. Si el nombre parece una
  variable a la que los programas obedecen (`PATH`, `LD_PRELOAD`, un proxy), lo dice antes:
  un secreto suele ser una contraseña, una clave o un token con un nombre propio, como
  `DEPLOY_TOKEN`. Con un nombre así, lo que dirige a un programa es el valor, así que
  también dice que el permiso se mantiene cuando el valor se cambia más adelante, y que
  `fipni show` nunca muestra el valor nuevo: aprobarías ese cambio sin verlo.
  El permiso es de ese secreto y de ningún otro. Se mantiene cuando cambia el
  valor, termina cuando se borra el secreto (así es también como se retira), y un secreto
  nuevo con el mismo nombre hay que permitirlo otra vez. `fipni secrets` muestra cuáles están
  permitidos. Para un secreto que no lo está, `fipni run` no inicia nada y dice qué comando
  usar.
- **Qué programa: solo uno que nadie más pueda cambiar.** El archivo del programa y todas las
  carpetas por encima de él tienen que ser del administrador o del usuario que ejecuta `fipni`,
  y ni su grupo ni todo el mundo pueden escribir en ellos. Lo mismo vale para un enlace al
  programa y para las carpetas por encima del enlace: quien puede cambiar un enlace decide a
  qué programa lleva. Con el usuario propio de Fipni, un script en tu carpeta personal se
  rechaza, porque los agentes que se ejecutan como tú podrían reescribirlo. Guárdalo donde
  solo el administrador pueda escribir, como `/usr/local/bin` (`ls -ld /usr/local/bin`
  muestra quién puede). El rechazo nombra el archivo o la carpeta que lo impide. **Lo que
  `fipni run` no puede comprobar** es lo que el programa lee o ejecuta después:
  `fipni run ... -- bash /home/you/deploy.sh` inicia `bash`, que pasa la comprobación, y
  `bash` ejecuta entonces un archivo que tus agentes pueden editar. Indica el programa mismo.
  En Windows el archivo no se comprueba.
- **Después de actualizar desde un Fipni anterior a `allow-run`,** ningún secreto está
  permitido todavía: permite una vez cada uno de los que uses con `fipni run`.

## Acceso automático a los secretos nuevos

Normalmente permites cada secreto a cada agente, de uno en uno. Con `fipni secrets auto-grant AGENT`,
ese agente puede leer cada secreto que se cree desde entonces, **sea del agente que sea**, en cuanto
se guarda. Nadie tiene que pedirlo, ni tú que aprobarlo.

> ⚠️ La clave de ese agente abre entonces todos los secretos futuros. Quien consiga su archivo de
> clave los tiene todos, así que cuida ese archivo más que ningún otro. Los agentes que comparten su
> usuario también pueden leerlo (mira [más abajo](#qué-protege-esto-y-qué-no)).

- **Los secretos que ya existen se quedan como están.** `auto-grant` muestra los que el agente no
  puede leer, con el comando `fipni secrets grant` para cada uno.
- El agente necesita una clave con el permiso `secret-read`; sin él, el comando se niega. Si pierde el
  permiso más adelante, los secretos nuevos no se abren a él. `fipni secrets` muestra qué agentes
  tienen acceso automático, y dice cuándo uno de ellos no recibe ninguno ahora, y por qué.
- **`auto-ungrant` vale al momento, para los secretos nuevos.** Si se está guardando un secreto en ese
  mismo instante, no se guarda nada, y el agente que lo crea recibe el aviso de intentarlo otra vez.
  Lo que el agente podía leer antes lo sigue pudiendo leer: el comando muestra esos secretos, con el
  comando `fipni secrets ungrant` para cada uno.
- `fipni secrets ungrant NAME AGENT` retira un secreto, como con cualquier otro.
- El secreto nuevo se cifra de una vez para quien lo crea, para este agente y para tu clave de
  recuperación. El valor no se vuelve a descifrar ni se muestra.
- El registro dice `auto_grant_on` y `auto_grant_off` cuando cambias esto, y `auto_grant_secret`, con
  el nombre del agente, por cada secreto que se abre así.
- `fipni revoke` también termina con esto.

## Copias de seguridad, restauración y la clave de recuperación

**Una copia de seguridad solo contiene los secretos cifrados, y nunca la clave de
desbloqueo.** Una copia copiada no le da a nadie los valores. Por eso una copia restaurada
empieza con sus secretos **bloqueados**: se ven los nombres, pero los valores no se pueden
leer. Para desbloquearlos:

```bash
fipni secrets recover
```

Te pide tu clave de recuperación (pégala y pulsa Intro; nunca se toma de la línea de comandos,
donde la shell la guardaría en su historial). Fipni comprueba que es la correcta, crea una clave
de desbloqueo nueva y claves nuevas para cada agente, y vuelve a cifrar todos los valores, en un
solo paso. Restaurar también anula la clave de cada agente: invítalos de nuevo y podrán leer lo
que podían antes. Un agente con [acceso automático](#acceso-automático-a-los-secretos-nuevos) lo
conserva, pero un secreto creado antes de que se una de nuevo no se abre a él.

> 🔴 **Sin la clave de recuperación, nadie puede leer los secretos restaurados**, ni siquiera
> tú. Se han perdido. Entonces bórralos (`fipni secrets remove NOMBRE`), vuelve a ejecutar
> `fipni secrets init` para tener claves nuevas, y guarda de nuevo cada valor desde su origen.

La clave de recuperación se ve en la pantalla mientras la pegas, como un código de invitación
en `fipni join`. Hazlo en tu propia terminal, no en un chat ni en una sesión que se grabe.

Ni `recover` ni `init` necesitan reiniciar Fipni: un Fipni en marcha nota que su clave de
desbloqueo cambió y usa la nueva desde la siguiente petición.

Si `init` o `recover` se cortan (por un corte de luz, por ejemplo), puede quedar en la carpeta
de datos un archivo cuyo nombre empieza por `.fipni-new-secrets.key-`: una clave de desbloqueo
nueva que nunca llegó a tomar su nombre. Si `fipni secrets` dice entonces BLOQUEADOS, puede ser la
clave que espera la base de datos: aparta `secrets.key` y cambia el nombre de ese archivo a
`secrets.key`; si `fipni secrets` sigue diciendo BLOQUEADOS, vuelve a poner el anterior. Si `fipni
secrets` dice que están desbloqueados, borra el archivo en espera.

## Permisos de las claves

Cuando invitas a un agente eliges qué puede hacer su clave:

```bash
fipni invite NAME                                  # un nombre nuevo: todo (por defecto)
fipni invite --rights pages-read NAME              # solo leer páginas
fipni invite --rights pages-read,secret-names NAME # ver también los nombres de los secretos, nunca los valores
```

| Permiso | Deja a la clave |
|---|---|
| `pages-read` | buscar, recorrer y leer páginas, su historial, la papelera y el registro; ver la lista de tareas |
| `pages-write` | crear, cambiar, mandar a la papelera y recuperar páginas; añadir tareas, traspasar trabajo y tomar, terminar o cancelar tareas (necesita `pages-read`) |
| `secret-names` | ver qué secretos existen, nunca sus valores |
| `secret-create` | guardar secretos nuevos, y pedir cambiar los suyos (necesita `secret-names`) |
| `secret-read` | leer los secretos que creó o que le permitieron leer, y pedir hacerlo (necesita `secret-names`) |

`fipni agents` muestra los permisos de cada agente y quién lo invitó. Para cambiarlos, dale al
agente una clave nueva: `fipni invite --replace --rights ... NOMBRE`, y vuelve a unirlo. Hasta que
el agente se una con la invitación nueva, su clave vieja conserva sus permisos viejos: `fipni
agents` muestra esos, y los de la invitación abierta en una línea aparte ("la clave de la
invitación abierta podrá: ..."). Una invitación que caduca sin usarse no cambia nada y deja de
mostrarse. **Los permisos solo crecen cuando los escribes:** para un nombre que Fipni conoce,
una invitación sin `--rights` (con o sin `--replace`, y tras una restauración) conserva los
permisos que tiene registrados: los de su invitación abierta, si no los de su clave, si no los
de una invitación que nunca usó. `--rights all` da todos los permisos. **Una
clave nunca tiene más que quien la invitó:** hoy solo invitas tú, pero Fipni aplica la regla
para cuando los agentes puedan. Los agentes que se unieron antes de que existieran los permisos
los tienen todos.

## Secretos en las páginas: el escáner de escritura

Fipni rechaza una página (nueva, cambiada o recuperada de la papelera) cuyo título, texto o fuentes
(con sus citas) parecen contener un secreto, y le dice al agente de qué tipo y en qué línea, o en qué
fuente, nunca el valor. Una página rechazada al salir de la papelera se queda en ella: quita el secreto
con `fipni redact --yes ID` y el agente podrá recuperarla. También revisa las etiquetas, todas las que envía una página nueva o un cambio, incluidas las que
la página ya tiene, y todas las de una página que sale de la papelera: una página con una etiqueta
así solo vuelve a guardarse con etiquetas sin ella. Un cambio que no envía etiquetas las deja como están.
Busca bloques de clave privada; tokens con formatos conocidos (las claves de Fipni, los códigos
de invitación, los enlaces y sesiones de la página web, GitHub, GitLab, AWS, DigitalOcean, Slack,
bots de Telegram, Hugging Face, xAI, Stripe, Google, JSON web tokens, cabeceras `Bearer`, y las
claves `sk-` al estilo de OpenAI y Anthropic y `tskey-` de Tailscale que contengan una cifra); una
contraseña dentro de una dirección (`esquema://usuario:contraseña@equipo`); y líneas como
`PASSWORD=...`, `api_key: ...` o `contraseña: ...` con un valor de 8 caracteres o más, al menos uno
de ellos una cifra o un símbolo (`-`, `_` y `.` no cuentan como símbolos).

Puede haber marcas de Markdown alrededor del nombre y del valor (`**Password:** ...`). En una fila
de una tabla, una línea que empieza con `|`, el valor también puede estar en la celda siguiente
(`| contraseña | ... |`).

Las frases normales pasan, como "La contraseña: generada en el primer arranque". Las marcas de
Markdown alrededor de un valor no cuentan para sus 8 caracteres, y la puntuación del final cuenta
para ellos, pero no como símbolo. El nombre corto `pass` debe empezar una palabra (`db_pass` y
`dbPass` lo hacen, `compass` no).

Los marcadores pasan: `TOKEN=<en los secretos de Fipni>`, `${DB_PASSWORD}`, `$DB_PASSWORD`,
`{{password}}`, `%PASSWORD%`, `$(una orden)`, `********`, `changeme`. La forma debe estar entera:
un valor que solo empieza con uno de esos signos se juzga como cualquier otro. También pasan una
ruta de archivo (`/run/...`, `~/...`, `./...`), un enlace de Markdown y un valor que es solo una
fecha, escrita como `2026-12-14`.

También pasan dos formas corrientes de escribir, y el resto de su línea se sigue revisando:
- una ronda de trabajo con su fecha y una lista de paquetes, escrita en inglés, como "The 2026-12-17
  pass: libtiff6 4.7, ntfy". Debe estar escrita exactamente así: "The", la fecha, `pass:`, un nombre
  en minúsculas y una coma detrás de él o de su versión;
- una orden escrita como código después de una frase que termina en "contraseña:", como "sin la
  contraseña: `DISPLAY=:0 sudo -A ...`". Cada ajuste delante de la orden debe ser el número de una
  pantalla (`:0`) o una ruta de archivo.

También se revisa la ruta de una página cuando se elige: para una página nueva, al moverla o al
recuperarla de la papelera en una ruta nueva. Una página que ya tiene una ruta así se puede seguir
cambiando, y mover a una mejor.

**Es una red, no una garantía.** Se le escapan:
- una contraseña hecha solo de letras, también con `-`, `_` o `.` entre ellas
  (`correct-horse-battery`) o con puntuación solo al final;
- una contraseña que es una fecha, escrita como `2026-12-14`;
- una contraseña de menos de 8 caracteres;
- una contraseña hecha de varias palabras con espacios entre ellas;
- una contraseña en una tabla que solo la nombra arriba, en el título de la columna, o cuyas filas
  no empiezan con `|`;
- un valor que empieza como una ruta de archivo, con `/`, o con un marcador entero;
- una contraseña en minúsculas y cifras escrita exactamente como una de esas listas de paquetes, y
  una dentro de una orden;
- un nombre en otro idioma, salvo `contraseña` (`clave` no se busca: tiene demasiados
  significados corrientes);
- cualquier secreto con un formato desconocido sin un nombre revelador delante.

No hay interruptor para desactivarlo: un agente que se encuentra con una falsa alarma reescribe
la página.

## Tachar un secreto del historial de una página

El texto guardado antes del escáner, o un valor que se le escapó, sigue en todas las versiones
de la página. Para tacharlo:

```bash
fipni redact PATH                            # muestra lo que quitaría, no cambia nada
fipni redact --yes PATH                      # lo hace, en todas las versiones guardadas
fipni redact --revision 3 --line 7 PATH      # una línea entera que el escáner no reconoce
fipni redact --revision 3 --source 2 PATH    # una fuente entera (la 2.ª), igual
```

El escáner revisa el título, las etiquetas, el texto y las fuentes (con sus citas) de cada versión. Una etiqueta se
quita entera. La que el escáner no reconoce se queda en las versiones que la tienen: ninguna opción indica una
etiqueta, y un agente solo puede dejarla fuera de la próxima versión de la página. Una clave privada se va entera, de su primera línea a la última, también cuando `--line` indica
su primera línea. Las opciones van antes de la página, como en todos los comandos `fipni`; la prueba sin `--yes`
muestra el comando exacto que hay que escribir. Detén antes el servidor (como para `accept` y
`revert`). Una página de la papelera se indica por su ID. Lo que muestra dice dónde, nunca qué.
Cada versión conserva su número, autor y hora, y el registro de actividad conserva cada línea,
más una que dice que hubo un tachado. Si se tacha la versión actual, el texto limpio se guarda
como una versión nueva de `person`.

**Las solicitudes de cambiar la página se cancelan,** las que te esperan y las que aprobaste y aún no
se han aplicado, porque Fipni guarda el texto que pondría cada una. Las cancela todas, también una que no
tenga nada que ver con lo que quitas, y dice sus números, también en la prueba sin `--yes`. Los agentes
pueden volver a pedirlo. Las solicitudes de tirar la página, moverla o recuperarla no guardan texto y se
quedan.

Después Fipni reescribe su base de datos (`fipni.db`), para que ni su índice de búsqueda ni esas
solicitudes guarden copia de las palabras antiguas, y una copia de seguridad hecha después del tachado
no las contiene. Si un tachado se interrumpió (se fue la luz, o el
disco estaba lleno), vuelve a ejecutar el mismo comando **con `--yes`**, aunque la ejecución sin
él no encuentre nada: `--yes` cancela esas solicitudes y reescribe la base de datos cada vez.

**Lo que el tachado no alcanza:** las copias de seguridad anteriores (aún contienen el texto
antiguo; bórralas si importa, conservando al menos una buena); la ruta de una página (mueve la
página, pero la ruta antigua queda en el registro de actividad y sigue llevando a ella); las mismas
palabras en otro sitio de Fipni (otra página, también una que cite a esta, una solicitud de crear o
cambiar otra página, una tarea); las copias en la carpeta
`conflicts/` de la carpeta de datos; las copias de la base de datos que Fipni guarda de antes de
actualizar; y los chats de los agentes. Si era un secreto real, cámbialo también en su origen.

**Las copias de antes de actualizar** son los archivos `fipni.db.before-upgrade-from-N` de la carpeta de
datos. Cuando hay alguna, `fipni redact --yes` las nombra al final, cada una con su fecha. La más nueva
puede haberla hecho el propio tachado, si es el primer comando después de una actualización. Fipni no las
borra: cada una es la vuelta atrás de esa actualización
([backups.md](backups.md#volver-a-una-versión-anterior-de-fipni)). Si el texto importa más que esa vuelta
atrás, borra tú el archivo.

## Qué protege esto, y qué no

| | ¿Protegido? |
|---|---|
| Una base de datos o una copia de seguridad copiadas | **Sí**: los valores y las claves de los agentes están cifrados; la clave de desbloqueo no está |
| Un agente que lee un secreto que no le permitieron | **Sí**, dos veces: la regla y el cifrado |
| Un agente que cambia un secreto, o quién puede leerlo | **Sí**: solo apruebas tú |
| Alguien que puede actuar como el usuario de Fipni, o como administrador | **No**: puede leer la clave de desbloqueo |
| Agentes que comparten un usuario en este ordenador | **No, entre ellos**: mira abajo |
| Un valor una vez que un agente lo ha leído | **No**: está en el chat y en la memoria de ese agente |

**Los agentes que comparten un usuario del sistema operativo cuentan como uno solo.** Cada uno
puede leer los archivos de clave de los otros, así que puede actuar como ellos, incluso como
quien creó un secreto. En un ordenador donde, por ejemplo, tres agentes funcionan como tú, un
secreto que cualquiera de ellos puede leer, en la práctica lo pueden leer los tres. La regla
sigue separando a los agentes de otros ordenadores, o con otros usuarios. Para que los secretos
de un agente no los lea otro del mismo ordenador, ejecútalo con un usuario propio (como hace
[own-user.md](own-user.md) con Fipni).
