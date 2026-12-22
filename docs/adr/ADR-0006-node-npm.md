# ADR-0006. Node.js con npm en el despliegue

Implementada · 2026-12-21

## Contexto

Las aplicaciones con package.json pueden necesitar herramientas distintas para compilar. Cada proyecto declara esas herramientas en sus dependencias y scripts. Orbix ya prepara una copia por despliegue y supervisa procesos.

## Decisión

Registrar un motor `node` en orbixd según [ADR-0004](ADR-0004-runtime-vs-process-manager-boundaries.md). Usar Node.js y npm del host. El motor ejecuta los scripts del proyecto en la copia y devuelve un LaunchSpec. El Process Manager conserva el control del árbol de procesos.

## Alternativas

- Una plantilla de comandos en el asistente cuesta menos al inicio, pero deja sin detección ni diagnóstico común a la CLI y a los despliegues automáticos. Es fácil retirarla, aunque quedarían comandos guardados.
- Instalar Node por aplicación permitiría versiones incompatibles en el mismo equipo. Implica mantener descargas, verificación y cachés por plataforma. Revertirlo exigiría provisionar cada versión en el host.

## Consecuencias

El operador debe mantener versiones compatibles y visibles para la cuenta del servicio. Los scripts ejecutan código con sus permisos, por lo que solo deben desplegarse fuentes de confianza. La reversión debe contemplar las aplicaciones guardadas con el nuevo tipo. Véase el [plan](../plans/node-npm-deploy.md).
