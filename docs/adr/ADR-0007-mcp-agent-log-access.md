# ADR-0007. Acceso de agentes a logs por MCP

Aceptada · 2026-12-27

## Contexto

Los agentes de IA necesitan leer los logs de las aplicaciones que gestiona orbixd. El Admin API usa un solo token con control total ([ADR-0003](ADR-0003-local-admin-api-and-webhook-isolation.md)), y los logs pueden contener datos sensibles o texto escrito por terceros.

## Decisión

- orbixd expone un servidor MCP de solo lectura en un listener propio y opt-in (`127.0.0.1:9093/mcp`). No monta `/api/v1` ni acepta el token de admin.
- Cada aplicación tiene el flag `agent_log_access`, apagado por defecto. Cada agente usa un token propio con aplicaciones permitidas, expiración y revocación. Se exige el flag y el token.
- El protocolo lo implementa el SDK oficial `github.com/modelcontextprotocol/go-sdk`, usado solo en la capa del listener. `internal/core` e `internal/service` no lo importan.
- El seguimiento en vivo usa llamadas con cursor y espera limitada. El cursor incluye un identificador de arranque para detectar reinicios.
- El contenido de los logs se entrega como datos no confiables, separado del texto del servidor.

## Alternativas

- Ampliar el Admin API con otro tipo de token evita un listener, pero mezcla credenciales de lectura con rutas que administran el host.
- Implementar el protocolo a mano evita una dependencia, pero obliga a mantener la compatibilidad con cada versión de MCP.

## Consecuencias

Hay un puerto y una dependencia más. El servidor no puede garantizar que un modelo ignore instrucciones escritas en un log; el agente debe tener permisos mínimos. La exposición remota queda para una fase posterior. Véase el [plan](../plans/mcp-agent-logs.md).
