# Plan de despliegue de aplicaciones Node.js con npm

Implementado en Windows el 21 de diciembre de 2026 · [Decisión de arquitectura](../adr/ADR-0006-node-npm.md)

## Estado de verificación

Pasaron las pruebas de Go, la compilación de CLI, daemon y frontend y el flujo HTTP de Node con Git y carpeta local en Windows. La migración sustituye la columna sin eliminar la tabla. Las consultas generadas ya enumeran las columnas por nombre. Quedan pendientes la ejecución en Linux, la prueba visual del asistente y el piloto en un host de destino. Las casillas indican implementación.

## Resultado esperado

Desde Nueva aplicación, registrar un repositorio Git o una carpeta local, elegir **Node.js (npm)** o **Auto**, compilar y arrancar un servicio que escuche en el puerto asignado. Permitir guardar borradores y repetir el flujo por CLI y API. Mantener los permisos y las estrategias de despliegue actuales.

Se asume que el proyecto define su compilador en `scripts.build`. La primera entrega cubre aplicaciones con proceso persistente. Una SPA que solo produce archivos estáticos necesitará un servidor configurado para servirlos. Quedan fuera la publicación directa de carpetas estáticas, otros gestores de paquetes y la instalación automática de Node.js.

## Secuencia de implementación

### 1. Admitir el tipo y conservar los datos

- [x] Añadir `RuntimeNode = "node"` en `internal/core/application.go`, tanto para aplicaciones completas como para borradores. Actualizar validación y mensajes en `internal/core/manifest.go`. Probar creación, edición y lectura por API.
- [x] Crear `migrations/0008_node_runtime.sql`. El CHECK de `migrations/0001_init.sql:16` rechaza el nuevo valor. Sustituir solo la columna mediante copia transaccional y conservar origen local y borradores. Preservar IDs, índices, referencias y datos dependientes. Evitar borrados en cascada al sustituir la tabla. Validar recuentos y `PRAGMA foreign_key_check` antes de confirmar. Revisar el esquema de sqlc y regenerar si corresponde.
- [x] Probar la migración en una base nueva y otra en versión 0007 con historial y relaciones. Bloquear la reversión si quedan filas de tipo node. En otro caso restaurar la restricción anterior sin perder datos.

### 2. Implementar el motor en el daemon

- [x] Crear `internal/adapter/runtime/node/` con la interfaz Engine real de `internal/adapter/runtime/runtime.go`. Registrar en `cmd/orbixd/main.go:189` después de Python y Go. Auto usa el primer motor coincidente. Buscar `package.json` en el directorio de trabajo seleccionado y respetar la elección explícita en proyectos mixtos.
- [x] Comprobar que la cuenta de orbixd resuelve Node y npm en Windows y Linux. Mostrar versiones en diagnósticos y errores accionables cuando falten herramientas. Validar el JSON y los scripts antes de instalar. Respetar la precedencia actual por etapa de configuración de aplicación, manifiesto y valor predeterminado.

| Etapa | Predeterminado propuesto | Configuración en orbix.yaml |
| --- | --- | --- |
| Instalación | `npm ci --include=dev` con package-lock.json o npm-shrinkwrap.json. Sin bloqueo, `npm install --include=dev` con advertencia de reproducibilidad. | `build.install_command` |
| Compilación | `npm run build` si existe el script. Si falta, registrar la omisión y permitir servicios JavaScript sin compilación. | `build.build_command` |
| Arranque | `npm start` con script start explícito. Si falta, pedir un comando de inicio antes de detener la versión activa. | `run.command` |

- [x] Si falla npm ci, conservar el error y detener el despliegue. Ejecutar en la copia de la versión, respetar cancelación y límites de tiempo y redactar secretos. Probar npm.cmd con rutas con espacios en Windows. Evitar concatenar datos del paquete en comandos de shell.
- [x] En `internal/adapter/source/local.go`, evitar copiar node_modules para proyectos npm sin alterar el origen ni excluir dependencias de otras aplicaciones. Probar subdirectorios y proyectos mixtos.
- [x] Reutilizar `internal/service/deploy_service.go:276` y su flujo de restauración. Entregar el puerto como `PORT` en LaunchSpec y comprobar que el servicio lo respeta. Validar el arranque antes de la parada de recreate. Reinicios y rollback deben reutilizar la versión preparada sin reinstalar.

### 3. Exponerlo al crear aplicaciones

- [x] Actualizar creación, edición y ayuda de runtimes en `cmd/orbix/main.go` y `cmd/orbix/cmd_phase4.go`. Revisar el paso del valor node por contratos, cliente Go y Wails.
- [x] En `cmd/orbix-desktop/frontend/src/views/DashboardAndApps.tsx:968`, ampliar Auto y agregar Node.js (npm). Explicar los valores predeterminados sin guardarlos como comandos explícitos. Mostrar cómo configurar el inicio si solo existe build. Verificar web y escritorio.
- [x] Añadir un ejemplo mínimo en `examples/` con lockfile, build que genere un archivo y start que lo sirva en PORT. Actualizar README, guías de instalación y docs/PROGRESS.md al completar la funcionalidad.

## Verificación y entrega

1. Probar detección pura y mixta, precedencia por etapa, manifiesto inválido, bloqueo desactualizado, ausencia de start, fallo de build y cancelación. Confirmar que los fallos previos al arranque dejan activa la versión anterior.
2. Ejecutar `go test ./...` en la raíz y en `cmd/orbix-desktop`. En su frontend ejecutar `npm ci` y `npm run build`. Compilar daemon y CLI. Comprobar que Python y Go siguen desplegando.
3. En Windows y Linux, desplegar el ejemplo desde Git y carpeta local. Verificar por HTTP el contenido generado, cambiarlo, redesplegar y recuperar el contenido previo con rollback. Detener el servicio y confirmar que se libera el puerto y no quedan procesos hijos.
4. Hacer un piloto con copia de seguridad de SQLite y una aplicación nueva. Verificar también aplicaciones antiguas en Auto que contengan package.json. Para revertir, detener despliegues, revisar aplicaciones node y Auto dependientes de Node, resolverlas con el operador y probar la migración descendente antes de volver al binario anterior.
