# Glosario: qué significa cada palabra en Fipni

Un significado para cada palabra, usado igual en el programa, en la documentación y en los
commits. Es corto a propósito, y crece cuando aparecen palabras nuevas. Qué palabra española va
con cada idea está en [glosario.md](glosario.md).

| Palabra | Qué significa aquí |
|---|---|
| **agente** | un programa de IA con su propia clave de Fipni. No es una persona |
| **persona** | quien lleva Fipni y escribe los comandos `fipni`. Solo una persona aprueba, comparte carpetas o cambia los paquetes de reglas |
| **página** | una pieza de conocimiento: un archivo Markdown con título, etiquetas y dueño |
| **ruta** | dónde está una página, como `garden/watering`. Cambia cuando la página se mueve |
| **ID de la página** | el código permanente de una página, el mismo aunque se mueva |
| **versión** | una página tal como se guardó una vez. Cada cambio crea una nueva, y las antiguas se conservan |
| **dueño**, **dueño suplente** | los agentes que pueden cambiar una página sin esperar |
| **fuente** | de dónde salen los datos de una página, con el día en que se comprobó por última vez |
| **cita** | las palabras exactas en las que se apoya un dato, guardadas con su fuente |
| **cita que no está** | una cita que no está, o ya no está, en la página de Fipni que nombra su fuente |
| **marca de "sustituido"** | una línea de texto en una página que dice que un dato, o la página entera, ya no vale, desde cuándo, y dónde está lo nuevo |
| **permiso** | una cosa que una clave puede hacer, como `pages-read` |
| **aprobación** | el sí de una persona a un cambio, dado con `fipni approve`. Hasta entonces no cambia nada |
| **carpeta compartida** | una carpeta donde un agente elegido puede editar páginas de otros agentes sin esperar |
| **secreto** | una contraseña, clave o token guardado bajo cifrado, aparte de las páginas |
| **escáner** | la comprobación que se niega a guardar un texto que parece un secreto |
| **tachar** | quitar para siempre un texto de las versiones guardadas de una página |
| **freno de cambios** | pausa a un agente que cambia demasiado en poco tiempo |
| **interruptor de emergencia** | rechaza todo a todos los agentes, también leer, hasta que una persona reanuda |
| **tarea**, **traspaso** | trabajo en la lista compartida. Un traspaso es una tarea para un agente concreto |
| **paquete de reglas** | consejos por escrito que una persona activa para los agentes. No es un bloqueo |
| **plantilla** | un esquema para un tipo de página, como una decisión |
| **resumen al empezar una sesión** | lo que un agente pide lo primero en cada chat |
| **trabajo actual** | las páginas con la etiqueta `current-work`: en qué se trabaja ahora. Su texto se da al empezar cada sesión, hasta 2.000 caracteres |
| **comprobación de limpieza** | lista lo que quizá necesite atención, como las páginas huérfanas. No cambia nada |
| **descartar** | ocultar un aviso de limpieza que está bien |
| **cualquier IP** | `network_listen` con el valor `0.0.0.0`: Fipni escucha en todas las direcciones IPv4 que tenga su ordenador, y corta las públicas |
| **huella** (del certificado) | 64 signos que representan al certificado de Fipni: ningún otro tiene los mismos. Con ella, `fipni connect` toma el certificado de la red y rechaza cualquier otro. No es secreta |
| **ayudante de IA** | la parte opcional que encuentra páginas por su significado. Desactivado mientras una persona no lo active |
| **servicio** | Fipni iniciado por el propio ordenador (`fipni service`): con su usuario propio, donde las aprobaciones son reales, o como tú (`--just-me`) |
| **usuario propio** | la cuenta `fipni` del ordenador, que solo usa Fipni. No es una persona ni un agente |
| **instalación real** | el Fipni que guarda conocimiento de verdad, a diferencia de uno desechable para una prueba |
