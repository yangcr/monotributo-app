# Monotributo App

App self-hosted y open source para monotributistas argentinos: emitir Factura C y Factura E, seguir el tope de la categoría, las cuotas, la constancia y el Buzón, contra los web services SOAP de ARCA. Es para una sola persona: cada uno la corre con su certificado y su CUIT.

> **Aviso.** Este proyecto no está afiliado a ARCA (ex AFIP) ni avalado por ella. En producción emite **comprobantes con validez fiscal** a tu nombre. Usalo bajo tu responsabilidad: probalo primero en homologación y en modo sólo lectura (`ARCA_READ_ONLY=true`), y revisá cada comprobante antes de emitirlo. Se distribuye sin garantía (ver [LICENSE](LICENSE)).

- **backend/**: Go (stdlib `net/http`, SQLite con `modernc.org/sqlite`, sin CGO).
- **frontend/**: React + Vite + Tailwind v4, paleta Catppuccin (Mocha oscuro / Latte claro).

En producción el backend sirve el frontend compilado: un solo contenedor y un solo puerto.

**Índice:** [Qué necesitás](#qué-necesitás) · [Instalación rápida](#instalación-rápida) · [Paso a paso en ARCA](#paso-a-paso-en-arca) · [Acceso desde afuera](#acceso-desde-afuera) · [Bot de Telegram](#bot-de-telegram) · [Respaldos](#respaldos) · [Actualizar](#actualizar) · [Problemas frecuentes](#problemas-frecuentes) · [Funciones](#funciones) · [Desarrollo](#desarrollo)

## Qué necesitás

- Una máquina siempre prendida (un servidor casero, una Raspberry Pi 4/5 o un VPS) con **Docker** y **Docker Compose**.
- Ser monotributista, con tu **CUIT** y **clave fiscal nivel 3** o superior (la piden los servicios de certificados de ARCA).
- Unos 30 minutos para el trámite en ARCA: homologación primero y producción después.
- Opcional: un dominio, si la vas a usar desde fuera de tu casa (ver [Acceso desde afuera](#acceso-desde-afuera)).

## Instalación rápida

```bash
git clone <url-del-repo> monotributo-app && cd monotributo-app
cp .env.example .env
docker compose build
docker compose up -d
```

Abrí `http://localhost:8080`. Arranca en **simulación** (`ARCA_ENV=mock`): datos de ejemplo, sin contactar a ARCA. Sirve para recorrer la app antes de hacer los trámites.

Después:

1. **Contraseña.** Generá el hash y pegalo en `.env`, en `APP_PASSWORD_HASH=` (la contraseña se ve en pantalla mientras la escribís):
   ```bash
   docker compose run --rm app hash-password
   ```
   Si no definís `APP_PASSWORD_HASH` ni `APP_PASSWORD`, la app no pide login.
2. **Homologación:** seguí [A. Homologación](#a-homologación-pruebas-sin-validez-fiscal). Emití alguna factura de prueba.
3. **Producción:** seguí [B. Producción](#b-producción). Empezá en sólo lectura y revisá que aparezcan tus facturas.
4. Cada vez que cambies `.env`: `docker compose up -d`.

> **Usuario del contenedor.** El contenedor corre como el UID/GID `1000:1000`, para poder escribir en `./data`. Si tu usuario tiene otro (lo ves con `id -u` e `id -g`, en macOS suele ser 501), agregá `UID=` y `GID=` con esos valores al `.env`.

## Paso a paso en ARCA

La app habla con ARCA con un **certificado digital** propio: un par clave privada + certificado que identifica a "este sistema" frente a ARCA. Hay uno para homologación (pruebas) y otro para producción, y no se mezclan:

| | Homologación | Producción |
|---|---|---|
| Dónde se tramita | WSASS | Administración de Certificados Digitales |
| Archivos | `data/certs/arca.key` y `arca.crt` | `data/certs/prod/arca.key` y `arca.crt` |
| Validez fiscal | No | **Sí** |

La clave privada (`arca.key`) se genera en tu máquina y **nunca se sube a ARCA**: a ARCA sólo va el pedido de certificado (`arca.csr`).

Los nombres de los menús de ARCA cambian de vez en cuando. Si alguno no coincide exactamente, buscá el más parecido.

### A. Homologación (pruebas, sin validez fiscal)

**1. Generá la clave y el pedido de certificado.** Reemplazá `20XXXXXXXXX` por tu CUIT, sin guiones:

```bash
docker compose run --rm app gen-csr -cuit 20XXXXXXXXX -o /data/certs
```

Crea `data/certs/arca.key` (no la compartas) y `data/certs/arca.csr`. El nombre del sistema (CN) es `monotributo-app`. Se cambia con `-cn`.

**2. Habilitá WSASS.** Entrá a [arca.gob.ar](https://www.arca.gob.ar) con tu clave fiscal y abrí el **Administrador de Relaciones de Clave Fiscal**. Ahí:

- *Adherir servicio* > **ARCA** > *Servicios interactivos* > **WSASS - Autogestión Certificados Homologación** > *Confirmar*.
- Salí y volvé a entrar a ARCA: WSASS aparece en tu lista de servicios.

**3. Creá el certificado en WSASS.** En WSASS, abrí **Nuevo Certificado**:

- *Nombre simbólico del DN*: `monotributo-app`, el mismo CN del paso 1.
- *Solicitud de certificado en formato PKCS#10*: pegá todo el contenido de `data/certs/arca.csr`, incluidas las líneas `-----BEGIN…` y `-----END…`.
- Confirmá. WSASS muestra el certificado (un bloque `-----BEGIN CERTIFICATE-----`). Copialo completo a un archivo nuevo `data/certs/arca.crt`.

**4. Autorizá los servicios.** En WSASS, abrí **Crear autorización a servicio**. Repetilo una vez por servicio:

- *Nombre simbólico del DN a autorizar*: `monotributo-app`.
- *CUIT del DN*: tu CUIT. *CUIT representada*: tu CUIT.
- *Servicio*: uno de estos:

| Servicio | Para qué |
|---|---|
| `wsfe` | Factura C |
| `wsfex` | Factura E (exportación) |
| `ws_sr_constancia_inscripcion` | Datos del padrón y constancia |
| `veconsumerws` | Buzón (Domicilio Fiscal Electrónico) |

**5. Configurá la app.** En `.env`, comentá el grupo de simulación, descomentá el de homologación y completá `ARCA_CUIT` con tu CUIT. Después `docker compose up -d`.

**6. Probá.** En **Configuración**:

- *Probar*: tiene que dar OK en los servicios (FEDummy).
- Puntos de venta: en homologación **no hace falta darlos de alta**. Escribí `1` para la Factura C y `2` para la Factura E.
- Emití una factura de prueba desde **Nueva factura**: ARCA devuelve un CAE de prueba.

> En homologación el padrón tiene datos de prueba. Es normal que diga "No existe persona con ese Id" para tu CUIT real. La categoría se puede cargar a mano en Configuración.

### B. Producción

**1. Dá de alta los puntos de venta para web services.** Los puntos de venta de *Comprobantes en línea* o del *Facturador* no se pueden usar por web services, así que hace falta uno nuevo para cada tipo de factura:

- En ARCA, abrí **Administración de puntos de venta y domicilios** (adherilo desde el Administrador de Relaciones si no lo tenés) > **A/B/M de Puntos de venta** > *Agregar*.
- *Número*: uno que no hayas usado nunca.
- *Nombre de fantasía*: el que quieras.
- *Sistema*:
  - Para la **Factura C**: **Factura Electrónica - Monotributo - Web Services**.
  - Para la **Factura E**: creá otro punto de venta con la opción de **exportación por web services** (en las consultas figura como `FEEWS`). Sólo si vas a exportar.
- *Domicilio*: tu domicilio fiscal. *Aceptar*.

**2. Generá otra clave y otro pedido**, separados de los de homologación. El CN (`-cn`) va a ser el alias del certificado en ARCA:

```bash
docker compose run --rm app gen-csr -cuit 20XXXXXXXXX -cn selfhosted -o /data/certs/prod
```

**3. Obtené el certificado.** Abrí **Administración de Certificados Digitales**. Si no lo tenés: Administrador de Relaciones > *Adherir servicio* > **ARCA** > *Servicios interactivos* > **Administración de Certificados Digitales**. Ahí:

- Elegí tu CUIT y hacé clic en *Agregar alias*.
- *Alias*: `selfhosted`, el mismo `-cn` del paso 2.
- *Archivo*: subí `data/certs/prod/arca.csr` y confirmá con *Agregar alias*.
- En la lista, abrí el alias con *Ver* y descargá el certificado. Guardalo como `data/certs/prod/arca.crt`.

**4. Delegá los servicios al certificado.** Abrí el **Administrador de Relaciones de Clave Fiscal** y hacé esto una vez por servicio:

- *Nueva Relación* > *Buscar* > **ARCA** > **WebServices** y elegí el servicio.
- En *Representante*, *Buscar* y elegí el certificado `selfhosted` (aparece como "computador fiscal"). *Confirmar*.

Los servicios:

- **Facturación Electrónica** (`wsfe`)
- **Facturación Electrónica de Exportación** (`wsfex`). Sólo si exportás.
- Opcional: **Consulta de constancia de inscripción** (`ws_sr_constancia_inscripcion`) y **Ventanilla Electrónica** (`veconsumerws`).

**5. Arrancá en sólo lectura.** En `.env`, descomentá el grupo de producción (`ARCA_ENV=prod`, `ARCA_ALLOW_PRODUCTION=true`, `ARCA_READ_ONLY=true`) y hacé `docker compose up -d`. En este modo la app consulta todo, pero rechaza pedir CAE y abrir comunicaciones del Buzón.

**6. Verificá.** En **Configuración**:

- Usá *Probar*.
- Usá *Consultar en ARCA* para ver los puntos de venta habilitados para web services, y elegí el de la Factura C y el de la Factura E.
- En **Facturación**, *Sincronizar con ARCA* trae lo emitido por web services.
- Lo emitido desde Comprobantes en línea se carga con **Importar PDFs**.

**7. Habilitá la emisión.** Cuando todo coincida con lo que ves en ARCA, poné `ARCA_READ_ONLY=false` y `docker compose up -d`. Desde ahí, cada factura que emitas es real.

## Acceso desde afuera

El contenedor escucha sólo en `127.0.0.1:8080`. **No publiques ese puerto directo a internet.** Opciones, de más simple a más trabajosa:

- **Sólo en tu red o por VPN:** con [Tailscale](https://tailscale.com) (o WireGuard) entrás desde el celular sin exponer nada.
- **Cloudflare Tunnel:** en Cloudflare Zero Trust, *Networks > Tunnels*, apuntá `monotributo.tudominio.com` a `http://localhost:8080`.
  - Si ya tenés `cloudflared` como servicio en el host, alcanza con agregar una *published application route*: `monotributo.tudominio.com` → `HTTP` `localhost:8080`.
  - Si no, descomentá el servicio `cloudflared` de `docker-compose.yml`, apuntá a `http://app:8080` y poné el token en `CLOUDFLARE_TUNNEL_TOKEN`.
  - Sumá una política de **Cloudflare Access** sobre el subdominio.
- **Proxy inverso propio** (Caddy, nginx, Traefik) con HTTPS, que pase `X-Forwarded-Proto: https` (la cookie de sesión se marca `Secure` con eso).

En todos los casos usá contraseña (`APP_PASSWORD_HASH`). Más detalles en [SECURITY.md](SECURITY.md).

## Bot de Telegram

Opcional. Te deja consultar el monotributo desde el celular y te avisa cuando hay algo que mirar, sin abrir la app. Usa *long polling*: no hace falta exponer la app ni abrir puertos.

**Comandos:**

| Comando | Qué responde |
|---|---|
| `/estado` | Categoría, facturado en 12 meses contra el tope, lo que te queda, la cuota del mes y el Buzón |
| `/facturas [n]` | Últimos comprobantes (10 por defecto, hasta 30) |
| `/meses` | Facturación de cada uno de los últimos 12 meses |
| `/cuotas` | Cuotas del monotributo y cuáles están vencidas sin marcar |
| `/pagada [AAAA-MM]` | Marca una cuota como pagada, con confirmación (sólo en la app; no paga nada) |
| `/buzon` | Comunicaciones sin leer (sólo el asunto: no las abre) |
| `/sincronizar` | Trae ya los comprobantes y el Buzón desde ARCA |

**Avisos automáticos**, una sola vez cada uno y entre las 9 y las 21:
- al llegar al 80, 90, 95 y 100% del tope de tu categoría;
- 3 días antes del vencimiento de la cuota, y si vence sin marcarla como pagada;
- comunicaciones nuevas en el Buzón;
- 10 días antes de la recategorización, con la categoría que te correspondería;
- 30, 7 y 1 día antes del vencimiento del certificado de ARCA;
- comprobantes emitidos fuera de la app con tus puntos de venta;
- si la sincronización con ARCA falla, y cuando vuelve a funcionar.

Para que los avisos estén al día, el bot trae comprobantes y encabezados del Buzón desde ARCA cada `TELEGRAM_SYNC_HOURS` horas (6 por defecto). Listar el Buzón no marca nada como leído.

El bot **no emite facturas ni abre comunicaciones del Buzón**.

**Configuración:**
1. En Telegram, hablale a [@BotFather](https://t.me/BotFather), mandá `/newbot` y elegí un nombre. Te da un token.
2. Agregalo al `.env` como `TELEGRAM_BOT_TOKEN=...` y reiniciá con `docker compose up -d`.
3. Mandale `/start` a tu bot. Lo va a ignorar, pero deja tu id en el log:
   ```bash
   docker compose logs app | grep "no autorizado"
   ```
4. Copiá el `chat_id` a `TELEGRAM_CHAT_ID=` en el `.env`, reiniciá otra vez y probá `/estado`.

El bot sólo responde a los chats de `TELEGRAM_CHAT_ID`. Tené en cuenta que los mensajes de un bot pasan por los servidores de Telegram sin cifrado de punta a punta: montos, clientes y asuntos del Buzón quedan ahí. Si el token se filtra, revocalo con `/revoke` en @BotFather. Fuera de producción, cada mensaje lleva la marca *[simulación]* u *[homologación]*.

## Respaldos

Todo lo importante está en `data/`:

| Archivo | Qué es | Si lo perdés |
|---|---|---|
| `data/certs/**/arca.key` | Clave privada del certificado | Hay que tramitar un certificado nuevo en ARCA |
| `data/certs/**/arca.crt` | Certificado | Se vuelve a descargar de ARCA |
| `data/monotributo-<entorno>.db` | Base SQLite: facturas, clientes, configuración, calculadora, cuotas pagadas | Las facturas se recuperan con *Sincronizar con ARCA* e *Importar PDFs* (ARCA las conserva); el resto se pierde |

Para un respaldo consistente, frená la app un momento:

```bash
docker compose stop
tar czf monotributo-backup-$(date +%F).tar.gz data .env
docker compose start
```

Guardá el archivo fuera de esa máquina y cifrado: tiene tu clave privada. Para restaurar, descomprimilo en la carpeta del proyecto y hacé `docker compose up -d`.

## Actualizar

```bash
git pull
docker compose up -d --build
```

El contenedor sólo toma de afuera `data/` y `.env`, así que reconstruirlo no toca tus datos. Al arrancar, la app crea en la base las tablas que falten.

## Problemas frecuentes

| Síntoma | Causa y solución |
|---|---|
| `permission denied` al escribir en `/data` | El UID del contenedor no coincide con el dueño de `./data`. Agregá `UID=` y `GID=` al `.env` (ver [Instalación rápida](#instalación-rápida)). |
| `gen-csr`: "arca.key ya existe" | No pisa una clave existente. Si querés empezar de cero, borrá a mano `arca.key` y `arca.csr` de esa carpeta. |
| WSAA: `coe.alreadyAuthenticated` | Ya hay un ticket vigente para ese certificado y servicio, pedido por otro sistema. Esperá a que venza (hasta 12 h). La app guarda sus tickets para no pedir uno en cada reinicio. |
| WSAA: `cms.cert.untrusted` o "computador no autorizado" | El certificado no corresponde a ese entorno (de homologación en producción o al revés), o falta delegar el servicio (paso 4). |
| Error `11002` o `1607` al sincronizar | Ese punto de venta no es de web services (por ejemplo, de Comprobantes en línea). Usá **Importar PDFs**. |
| La tabla de categorías no se actualiza | Configuración muestra el último error. Si ARCA cambió su página, la app sigue con la tabla incluida en el código. |

## Funciones

| Sección | Qué hace | Fuente |
|---|---|---|
| Dashboard | Facturado en 12 meses comparado con el tope de la categoría, cuota, próximo vencimiento, acciones requeridas y últimas facturas | WSFEv1/WSFEXv1 (sync), padrón, tabla de categorías |
| Facturación | Gráfico mensual (emitidas en la app y en otros sistemas), historial, filtros, CSV, duplicar, anular con nota de crédito y PDF con QR. **Importar PDFs**: carga facturas emitidas fuera de los puntos de venta de web services leyendo su código QR de ARCA | WSFEv1 / WSFEXv1, QR (RG 4892) |
| Nueva factura | Factura C (consumidor final, CUIT, DNI) y Factura E de exportación (país, CUIT del país, idioma, moneda y cotización). Clientes guardados. Calculadora "¿Cuánto facturar?" con rubros de gastos configurables y el margen hasta el tope | `FECAESolicitar`, `FEXAuthorize` |
| Deudas | Cuotas mensuales con su vencimiento (día 20 o el siguiente día hábil), monto por categoría y registro de pagos | Local (ver limitaciones) |
| Categorías | Tabla vigente de ARCA (A a K) por actividad, tu categoría, la que te correspondería por lo facturado y dónde caés dentro del tope | Página de categorías de ARCA |
| Constancias | Datos de inscripción del padrón (imprimible) y accesos a F.152 y F.184 en ARCA | `ws_sr_constancia_inscripcion` |
| Buzón | Comunicaciones del Domicilio Fiscal Electrónico de los últimos 360 días | Ventanilla Electrónica (`veconsumerws`) |
| Bot de Telegram | Consultas desde el celular y avisos de tope, cuotas, Buzón, recategorización y certificado ([ver arriba](#bot-de-telegram)) | Los mismos datos de la app |

### Limitaciones

- **Deudas:** ARCA no tiene un web service público de cuenta corriente ni de generación de VEP para monotributistas (sólo se consulta entrando con clave fiscal, que esta app no pide ni guarda). Acá la deuda se calcula con los pagos que registrás ("Ya la pagué"). El código deja preparado el lugar para un proveedor real.
- **F.152, F.184 y constancia de opción:** tampoco tienen web service. La app enlaza al Portal Monotributo.
- **Buzón:** abrir una comunicación *no leída* llama a `consumirComunicacion`, y **ARCA la marca como leída**, con efecto de notificación. Por eso la UI pide confirmación. Listar las comunicaciones no las marca como leídas. Los adjuntos (MTOM) todavía no se descargan.
- **Sincronizar con ARCA:** importa los comprobantes de los puntos de venta configurados (`FECompConsultar` / `FEXGetCMP`), por ejemplo los emitidos desde otro sistema por web service con ese mismo punto de venta. Los emitidos desde "Comprobantes en línea" usan otro punto de venta y no se pueden consultar por estos servicios (ARCA responde error 11002 o 1607). Para esos, usá **Importar PDFs** en Facturación: del QR se toman la fecha, el número, el importe, la moneda y el CAE, y el cliente y el país se completan con la última factura al mismo receptor. Las repetidas se saltean.
- **Tabla de categorías:** ARCA no la expone por web service, pero la publica en [su página de categorías](https://www.arca.gob.ar/monotributo/categorias.asp). En homologación y producción la app lee esa página al arrancar y una vez por día, valida la tabla (categorías A a K, topes crecientes, totales = impuesto + SIPA + obra social) y guarda la última válida. Si la página cambia de formato, sigue con la tabla incluida en el código (`backend/internal/monotributo/monotributo.go`) y lo muestra en Configuración. Se desactiva con `MONOTRIBUTO_TABLA_AUTO=false`.
- **Ingresos Brutos:** la cuota que muestra la app es la nacional (impuesto integrado, SIPA y obra social). El componente provincial de Ingresos Brutos del Monotributo Unificado depende de cada jurisdicción y no está incluido.
- Fuera de alcance por ahora: facturación masiva y facturas recurrentes.

## Entornos de ARCA

| `ARCA_ENV` | Qué hace |
|---|---|
| `mock` (default) | Simulación en memoria con datos de ejemplo. No contacta a ARCA. |
| `homo` | Homologación (testing) de ARCA. Hace falta un certificado de WSASS. |
| `prod` | Producción. **Bloqueado** salvo con `ARCA_ALLOW_PRODUCTION=true`. Usa su propio certificado en `data/certs/prod/`. |

`ARCA_READ_ONLY=true` deja la app en modo sólo lectura en cualquier entorno: consulta comprobantes, padrón y parámetros, pero rechaza pedir CAE (`FECAESolicitar`, `FEXAuthorize`) y abrir comunicaciones del Buzón. Es la forma recomendada de validar producción.

Cada entorno usa su propia base (`data/monotributo-<env>.db`), así los datos nunca se mezclan. La UI siempre muestra en qué entorno estás.

## Desarrollo

Hace falta Go 1.27 y Node 22 con pnpm. La configuración va en el mismo `.env` de la raíz (ver `.env.example`). Arriba tiene un grupo de variables por entorno: dejá **uno** sin comentar. El backend lee `ENV_FILE` si está definido, y si no `.env` o `../.env`. Las variables definidas en la terminal tienen prioridad. En desarrollo usa `data/` y `frontend/dist` de la raíz.

```bash
# backend (puerto 8080), con el entorno activo en .env
cd backend && go run ./cmd/server

# otro entorno al mismo tiempo, sin editar .env (la terminal pisa al archivo)
cd backend && ARCA_ENV=homo ARCA_ALLOW_PRODUCTION=false ARCA_READ_ONLY=false PORT=8081 go run ./cmd/server

# frontend (puerto 5173, con proxy de /api a :8080)
cd frontend && pnpm install && pnpm dev
```

Sin Docker, los subcomandos son `go run ./cmd/server gen-csr …` y `go run ./cmd/server hash-password`, desde `backend/` (con `-o ../data/certs` para que los archivos queden en el `data/` de la raíz).

Tests: `cd backend && go test ./...` (con `-short` se saltean los más lentos).

## Referencias de ARCA usadas

- WSAA: Especificación Técnica 1.2.2. Homologación: `https://wsaahomo.afip.gov.ar/ws/services/LoginCms`
- WSFEv1: Manual RG 4291 v4.8 (incluye `CondicionIVAReceptorId`, obligatorio por RG 5616)
- WSFEXv1: Manual v3.1.0
- ws_sr_constancia_inscripcion: Manual v4.1 (`getPersona_v2`)
- Ventanilla Electrónica: VE-CU-WS-Consumir-Comunicaciones v1.4.0
- Categorías: https://www.arca.gob.ar/monotributo/categorias.asp

## Mantenimiento

- **Tabla de categorías:** se actualiza sola (ver *Limitaciones*). Igual conviene actualizar `Embedded` en `backend/internal/monotributo/monotributo.go` cada semestre (febrero y agosto), para que las instalaciones nuevas o sin internet arranquen con la tabla vigente. Para probar el parser contra la página real: guardala y corré `ARCA_CATEGORIAS_HTML=/ruta/categorias.html go test ./internal/monotributo -run Real -v`.
- **Normativa:** cambios de ARCA en los web services (campos nuevos, como `CondicionIVAReceptorId` en 2025) se reflejan en `backend/internal/arca/`. Los tests de ese paquete validan los pedidos SOAP contra servidores falsos.

## Licencia

[GNU AGPL-3.0 o posterior](LICENSE). Podés usarla, modificarla y redistribuirla; si ofrecés una versión modificada como servicio a otras personas, tenés que publicar el código de esa versión.
