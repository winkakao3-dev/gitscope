# GitScope

Analizador visual de repositorios Git. Le pasas un repo y te devuelve su estado real:
lenguajes, tamaño, historia, riesgo, deudas y un **Repository Health** de 0 a 100
con desglose por dimensiones y la evidencia detrás de cada número.

```
$ gitscope ~/code/gin

GitScope gin
master @ dcaa4296 · 130 files · 28,617 lines · analysed in 168ms

Repository Health: 87/100  (B)
Solid, with a few things worth fixing.

Architecture    ██████████████░░░░░░  72
Testing         ███████████████████░  95
Documentation   ████████████████░░░░  84
Dependencies    ████████████████████ 100
```

Escrito en Go. Binario único, sin dependencias en runtime, sin red, solo lectura.

## Instalación

```bash
git clone https://github.com/gitscope/gitscope && cd gitscope
go build -o gitscope ./cmd/gitscope
# opcional
sudo mv gitscope /usr/local/bin/
```

Requiere Go 1.24+ para compilar y `git` en el PATH para leer el historial.

## Uso

```bash
gitscope                          # repo actual, informe en terminal
gitscope ~/code/app               # otro repo
gitscope . -f html --open         # mapa visual autocontenido, abre el navegador
gitscope . -f json -o app.json    # export para pipelines y dashboards
gitscope . -f all                 # terminal + json + html
gitscope . -q -f html             # sin salida por terminal
```

| Flag | Por defecto | Qué hace |
|---|---|---|
| `-f` | `terminal` | Formato: `terminal`, `json`, `html` o `all` (separados por coma) |
| `-o` | `gitscope-<repo>.<ext>` | Fichero de salida (o directorio) |
| `--open` | `false` | Abre el HTML generado |
| `-q` | `false` | Suprime el informe de terminal |
| `-j` | núcleos del equipo | Workers paralelos para análisis de ficheros |
| `--version` | — | Versión |

## Qué mide

| Sección | Contenido |
|---|---|
| **Languages** | Reparto por líneas, ficheros y bytes, con color por lenguaje |
| **Size** | LOC, comentarios, líneas en blanco, funciones, media y máximo por fichero |
| **Contributors** | Commits, líneas añadidas/eliminadas, días activos, ownership y bus factor |
| **Most modified** | Ficheros con más churn: cuántas veces, cuánto y quién |
| **Hotspots** | Donde el churn y la complejidad colisionan — los ficheros que rompen producción |
| **Complexity** | Puntos de decisión por fichero, densidad y distribución |
| **Dependencies** | Grafo interno de paquetes, ciclos de import, fan-in/fan-out, paquetes externos por ecosistema |
| **TODO / FIXME** | Marcadores de deuda con fichero, línea, autor y antigüedad |
| **Commit history** | Commits por mes, por día y hora, tipos (conventional commits), velocidad y racha |
| **Project map** | Treemap navegable + grafo de dependencias con layout de fuerzas |

## Modelo de puntuación

Cuatro dimensiones con peso fijo. Cada una empieza en 100 y gana o pierde puntos
mediante *findings* que llevan adjunta la evidencia, así el número se puede discutir.

| Dimensión | Peso | Señales |
|---|---|---|
| Architecture | 0.30 | ciclos de import, ficheros gigantes, profundidad del árbol, anidamiento, fan-out, módulos dios |
| Testing | 0.25 | ratio de ficheros de test, volumen de test, paquetes sin tests, CI configurado |
| Documentation | 0.20 | README, densidad de comentarios, directorio `docs/`, contributing/changelog/license |
| Dependencies | 0.25 | densidad de dependencias, lockfile, versiones sin fijar, nº de ecosistemas |

Composite → nota: `A+ ≥ 95 · A ≥ 88 · B ≥ 78 · C ≥ 68 · D ≥ 55 · F`.

La complejidad ciclomática es una **aproximación**: cuenta puntos de decisión
(`if`, `for`, `case`, `catch`, `&&`, `||`, …) por fichero. No es McCabe exacto — eso
exigiría un parser por lenguaje — pero es estable y comparable entre ficheros del
mismo lenguaje.

## Arquitectura

```
cmd/gitscope        CLI y orquestación
internal/repo       apertura y snapshot del repositorio (go-git)
internal/history    commits, autores y churn (git log --numstat)
internal/languages  catálogo de lenguajes y detección
internal/metrics    LOC, complejidad, hotspots
internal/deps       grafo de dependencias y manifiestos
internal/todos      marcadores de deuda
internal/health     scoring en cuatro dimensiones
internal/graph      árbol del proyecto para el mapa visual
internal/report     agregado + renderizadores terminal, JSON y HTML
```

El diseño completo, con los structs y el flujo de datos, está en
[`docs/DESIGN.md`](docs/DESIGN.md).

El historial se lee con `git log --numstat` en una sola pasada: el diff en C es uno
o dos órdenes de magnitud más rápido que recalcular cada commit desde Go. El árbol
de ficheros y sus contenidos salen de `go-git`, así que no hay `exec` en el camino
caliente.

## Formato HTML

El HTML es autocontenido: un único fichero sin CDN, sin assets externos, se abre
desde disco sin red. Incluye treemap navegable, grafo de dependencias arrastrable,
series temporales, mapa de calor de horas y tablas de riesgo.

## Roadmap

- `gitscope diff main..feature` — comparativa entre ramas
- Detección de código duplicado por fingerprint de tokens
- Modo `--watch` para CI: falla si el health baja de un umbral
- Acoplamiento temporal: ficheros que siempre cambian juntos

## Licencia

MIT.
