# Monotributo App

App self-hosted y open source para monotributistas argentinos: emitir Factura C y Factura E, seguir el tope de la categoría, las cuotas, la constancia y el Buzón, contra los web services SOAP de ARCA. Es para una sola persona: cada uno la corre con su certificado y su CUIT.

> **Aviso.** Este proyecto no está afiliado a ARCA (ex AFIP) ni avalado por ella. En producción emite **comprobantes con validez fiscal** a tu nombre. Usalo bajo tu responsabilidad: probalo primero en homologación y en modo sólo lectura (`ARCA_READ_ONLY=true`), y revisá cada comprobante antes de emitirlo. Se distribuye sin garantía (ver [LICENSE](LICENSE)).

- **backend/**: Go (stdlib `net/http`, SQLite con `modernc.org/sqlite`, sin CGO).
- **frontend/**: React + Vite + Tailwind v4, paleta Catppuccin (Mocha oscuro / Latte claro).

En producción el backend sirve el frontend compilado: un solo contenedor y un solo puerto, que es lo que necesita un túnel de Cloudflare.

## Funciones

| Sección | Qué hace | Fuente |
|---|---|---|
| Dashboard | Facturado en 12 meses comparado con el tope de la categoría, cuota, próximo vencimiento, acciones requeridas y últimas facturas | WSFEv1/WSFEXv1 (sync), padrón, tabla de categorías |
| Facturación | Gráfico mensual (emitidas en la app y en otros sistemas), historial, filtros, CSV, duplicar, anular con nota de crédito y PDF con QR. **Importar PDFs**: carga facturas emitidas fuera de los puntos de venta de web services leyendo su código QR de ARCA | WSFEv1 / WSFEXv1, QR (RG 4892) |
| Nueva factura | Factura C (consumidor final, CUIT, DNI) y Factura E de exportación (país, CUIT del país, idioma, moneda y cotización). Clientes guardados. Calculadora "¿Cuánto facturar?" con rubros de gastos configurables y el margen hasta el tope | `FECAESolicitar`, `FEXAuthorize` |
| Deudas | Cuotas mensuales con su vencimiento (día 20 o el siguiente día hábil), monto por categoría y registro de pagos | Local (ver limitaciones) |
| Constancias | Datos de inscripción del padrón (imprimible) y accesos a F.152 y F.184 en ARCA | `ws_sr_constancia_inscripcion` |
| Buzón | Comunicaciones del Domicilio Fiscal Electrónico de los últimos 360 días | Ventanilla Electrónica (`veconsumerws`) |

### Limitaciones

- **Deudas:** ARCA no tiene un web service público de cuenta corriente ni de generación de VEP para monotributistas (sólo se consulta entrando con clave fiscal, que esta app no pide ni guarda). Acá la deuda se calcula con los pagos que registrás ("Ya la pagué"). El código deja preparado el lugar para un proveedor real.
- **F.152, F.184 y constancia de opción:** tampoco tienen web service. La app enlaza al Portal Monotributo.
- **Buzón:** abrir una comunicación *no leída* llama a `consumirComunicacion`, y **ARCA la marca como leída**, con efecto de notificación. Por eso la UI pide confirmación. Listar las comunicaciones no las marca como leídas. Los adjuntos (MTOM) todavía no se descargan.
- **Sincronizar con ARCA:** importa los comprobantes de los puntos de venta configurados (`FECompConsultar` / `FEXGetCMP`), por ejemplo los emitidos desde otro sistema por web service con ese mismo punto de venta. Los emitidos desde "Comprobantes en línea" usan otro punto de venta y no se pueden consultar por estos servicios (ARCA responde error 11002 o 1607). Para esos, usá **Importar PDFs** en Facturación: del QR se toman la fecha, el número, el importe, la moneda y el CAE, y el cliente y el país se completan con la última factura al mismo receptor. Las repetidas se saltean.
- **Tabla de categorías:** ARCA no la expone por web service, pero la publica en [su página de categorías](https://www.arca.gob.ar/monotributo/categorias.asp). En homologación y producción la app lee esa página al arrancar y una vez por día, valida la tabla (categorías A a K, topes crecientes, totales = impuesto + SIPA + obra social) y guarda la última válida. Si la página cambia de formato, sigue con la tabla incluida en el código (`backend/internal/monotributo/monotributo.go`) y lo muestra en Configuración. Se desactiva con `MONOTRIBUTO_TABLA_AUTO=false`.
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

La configuración va en un único `.env` en la raíz (ver `.env.example`). Arriba tiene un grupo de variables por entorno: dejá **uno** sin comentar. El backend lee `ENV_FILE` si está definido, y si no `.env` o `../.env`. Las variables definidas en la terminal tienen prioridad. En desarrollo usa `data/` y `frontend/dist` de la raíz.

```bash
# backend (puerto 8080), con el entorno activo en .env
cd backend && go run ./cmd/server

# otro entorno al mismo tiempo, sin editar .env (la terminal pisa al archivo)
cd backend && ARCA_ENV=homo ARCA_ALLOW_PRODUCTION=false ARCA_READ_ONLY=false PORT=8081 go run ./cmd/server

# frontend (puerto 5173, con proxy de /api a :8080)
cd frontend && pnpm install && pnpm dev
```

Tests: `cd backend && go test ./...` (con `-short` se saltean los más lentos).

## Homologación paso a paso

1. Generá la clave privada y el pedido de certificado:
   ```bash
   cd backend && go run ./cmd/server gen-csr -cuit 20XXXXXXXXX -o ./data/certs
   ```
2. Entrá a ARCA con tu clave fiscal y, en el **Administrador de Relaciones de Clave Fiscal**, adherí el servicio **"WSASS - Autogestión Certificados Homologación"**.
3. En WSASS, en **Nuevo Certificado**, usá el alias `monotributo-app` y pegá el contenido de `data/certs/arca.csr`. Guardá el certificado que devuelve como `data/certs/arca.crt`.
4. En WSASS, en **Crear autorización a servicio**, autorizá ese alias para:
   `wsfe`, `wsfex`, `ws_sr_constancia_inscripcion` y `veconsumerws`.
5. En `.env` poné `ARCA_ENV=homo` y `ARCA_CUIT=<tu CUIT>`, y levantá la app.
6. En **Configuración**, usá **Probar** (FEDummy) y **Consultar en ARCA** para ver los puntos de venta. Elegí uno para la Factura C y otro para la Factura E.

> Si WSAA responde `coe.alreadyAuthenticated`, ya hay un ticket vigente para ese certificado y servicio, emitido por otro sistema. La app guarda sus tickets en SQLite para no pedir uno nuevo en cada reinicio.

## Producción

1. Generá otra clave y otro pedido, separados de los de homologación:
   ```bash
   cd backend && go run ./cmd/server gen-csr -cuit 20XXXXXXXXX -cn selfhosted -o ../data/certs/prod
   ```
2. En ARCA, en **Administración de Certificados Digitales** (si no lo tenés, adherilo desde el Administrador de Relaciones), agregá el alias `selfhosted`, subí `arca.csr` y descargá el certificado como `data/certs/prod/arca.crt`.
3. En el **Administrador de Relaciones de Clave Fiscal**, entrá a *Nueva Relación*, después a *Buscar* > **ARCA** > **WebServices** y elegí el servicio. Como *Representante* elegí el certificado `selfhosted`. Hacelo para:
   - Facturación Electrónica (`wsfe`)
   - Facturación Electrónica de Exportación (`wsfex`)
   - Opcional: Consulta de constancia de inscripción (`ws_sr_constancia_inscripcion`) y Ventanilla Electrónica (`veconsumerws`).
4. Validalo primero en sólo lectura: `ARCA_ENV=prod ARCA_ALLOW_PRODUCTION=true ARCA_READ_ONLY=true`.

## Self-hosting con Docker y Cloudflare Tunnel

```bash
cp .env.example .env        # elegí el grupo del entorno, completá ARCA_CUIT y APP_PASSWORD
mkdir -p data/certs         # copiá arca.crt / arca.key acá
docker compose up -d --build
```

- El contenedor escucha sólo en `127.0.0.1:8080`. Corre como tu UID/GID (por defecto `1000:1000`) para poder escribir en `./data`.
- **Túnel:** en Cloudflare Zero Trust, en *Networks > Tunnels*, apuntá `monotributo.tudominio.com` a `http://localhost:8080`, o a `http://app:8080` si usás el servicio `cloudflared` comentado en `docker-compose.yml`.
- **Si ya tenés `cloudflared` instalado en el host** (servicio con token), no hace falta el contenedor: agregá una *published application route* `monotributo.tudominio.com` → `HTTP` `localhost:8080`.
- **Acceso:** además del login de la app (`APP_PASSWORD` o `APP_PASSWORD_HASH`), conviene una política de **Cloudflare Access** sobre el subdominio. Si no definís contraseña, la app no pide login. Ver [SECURITY.md](SECURITY.md).
- Para generar el hash de la contraseña: `docker run --rm -i monotributo-app:latest hash-password`.
- **Actualizar:** después de cambiar el código, `docker compose up -d --build`. El contenedor sólo toma de afuera `data/` y `.env`.
- **Backup:** `data/` contiene la base SQLite y la clave privada del certificado.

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
