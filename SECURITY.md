# Seguridad

Esta app firma pedidos a ARCA con **tu certificado**: quien llegue a ella puede emitir facturas a tu nombre y leer tu Domicilio Fiscal Electrónico. Tomá estas precauciones antes de exponerla.

## Antes de publicarla en internet

- **Definí una contraseña** (`APP_PASSWORD`, o mejor `APP_PASSWORD_HASH` generado con `server hash-password`). Sin contraseña la app no pide login; sólo avisa en el log.
- **Poné una capa de acceso adelante**, por ejemplo una política de **Cloudflare Access** sobre el subdominio (código por email, o el proveedor de identidad que uses).
- **No publiques el puerto**: el `docker-compose.yml` escucha sólo en `127.0.0.1`. Entrá por el túnel o por una VPN.
- Empezá en homologación y, en producción, con `ARCA_READ_ONLY=true` hasta validar todo.

## Qué protege la app

- Sesión por cookie `HttpOnly`, `SameSite=Lax` y `Secure` detrás de HTTPS (por ejemplo el túnel de Cloudflare).
- Mutaciones sólo con `Content-Type: application/json` (protección contra CSRF).
- Límite de intentos de login: 5 por IP y 30 en total cada 15 minutos.
- Producción bloqueada salvo `ARCA_ALLOW_PRODUCTION=true`, y modo sólo lectura opcional (`ARCA_READ_ONLY=true`).
- El certificado y su clave privada nunca salen del servidor; la API sólo informa el alias y el vencimiento.

## Datos sensibles y backups

- `data/` tiene la base SQLite (comprobantes, padrón, Buzón, tickets de acceso a ARCA) y **la clave privada del certificado** (`data/certs/**/arca.key`). La base **no está cifrada**: protegé la carpeta (permisos `700`) y cifrá los backups.
- `.env` tiene tu CUIT y la contraseña de la app. Está en `.gitignore`: no lo subas a ningún repositorio.
- Si se filtra la clave privada, revocá el certificado en ARCA (*Administración de Certificados Digitales* o WSASS) y generá uno nuevo con `server gen-csr`.

## Reportar una vulnerabilidad

No abras un issue público. Escribí de forma privada a quien mantenga el repositorio (por ejemplo con *Security advisories* de GitHub) con los pasos para reproducirla.
