# GitScope — Diseño y clases

Analizador visual de repositorios Git. Le pasas un repo y te devuelve un diagnóstico
legible de su estado real: lenguajes, tamaño, historia, riesgo y un **Repository Health**
de 0 a 100 con desglose por dimensiones.

**Lenguaje elegido: Go.**

Rust era la otra opción. Va a Go porque:

- El 80 % del trabajo es I/O y parseo de texto, no cómputo intensivo. Las goroutines +
  canales con worker pool dan paralelismo real sobre miles de archivos con 10 líneas de código.
- `go-git` abre el repositorio, resuelve HEAD y recorre el árbol sin procesos externos.
- `go:embed` permite meter la UI web dentro del binario → un solo ejecutable, cero assets sueltos.
- Compila en ~2 s. Iterar duele menos.

---

## 1. Filosofía

Un analizador que miente no sirve. Tres reglas:

1. **Todo número se puede rastrear.** Cada métrica del reporte viene de una función con
   nombre, no de un heurístico mágico enterrado.
2. **Sin red, sin secretos.** Solo lectura. Nunca sube nada, nunca escribe en el repo analizado.
3. **Rápido o no existe.** Objetivo: < 3 s en un repo de 10 k archivos. Si un análisis es
   caro (blame, grafo), se hace *lazy* y se cachea.

---

## 2. Estructura de carpetas

```
gitscope/
├── cmd/gitscope/main.go          # CLI: flags, orquestación, salida
├── internal/
│   ├── repo/                     # Apertura y snapshot del repositorio (go-git)
│   ├── history/                  # Commits, autores, churn temporal (git log --numstat)
│   ├── languages/                # Detección de lenguaje por extensión/shebang
│   ├── metrics/                  # LOC, complejidad, hotspots
│   ├── deps/                     # Grafo de dependencias (internas y externas)
│   ├── todos/                    # TODO / FIXME / HACK / XXX
│   ├── health/                   # Scoring en 4 dimensiones + composite
│   ├── graph/                    # Árbol del proyecto → mapa visual
│   └── report/                   # Renderizadores: terminal, JSON, HTML
└── web/                          # UI autocontenida (embebida con go:embed)
```

---

## 3. Clases / structs principales

### 3.1 Núcleo

```go
// repo.Repository — snapshot inmutable de lo que se está analizando.
type Repository struct {
    Path      string            // ruta en disco
    Name      string            // nombre de la carpeta
    RemoteURL string            // origin remoto, si existe
    Head      *CommitRef        // HEAD: hash, rama, fecha
    Files     []FileEntry       // archivos trackeados (excluye .git, lockfiles, binarios)
    Worktree  *object.Tree      // árbol de HEAD
    Repo      *git.Repository   // handle go-git
}

type FileEntry struct {
    Path string
    Size int64
    Lang Language   // lenguaje detectado
    IsBinary bool
    IsGenerated bool // min.js, dist/, *.pb.go, migrations autogeneradas...
    IsTest bool
}
```

```go
// languages.Language — catálogo estático de lenguajes soportados.
type Language struct {
    Name       string   // "Go", "TypeScript"
    Color      string   // hex para el mapa visual
    Extensions []string // [".go"]
    Filenames  []string // ["Dockerfile", "Makefile"]
    LineComment string  // "//"
    BlockStart, BlockEnd string
    BranchKeywords []string // para complejidad
}
```

### 3.2 Historia

```go
// history.Commit
type Commit struct {
    Hash      string
    Author    Author
    Date      time.Time
    Message   string
    Type      string  // feat|fix|refactor|docs|chore|other (convencional commits)
    Files     int     // archivos tocados
    Insertions, Deletions int
}

// history.Author
type Author struct {
    Name, Email    string
    Commits        int
    Insertions, Deletions int
    First, Last    time.Time
    ActiveDays     int
    FilesTouched   map[string]int   // para detectar "dueños" de zonas
    Ownership      float64          // % del total de commits
}

// history.FileChurn — cuántas veces se tocó un archivo y cuánto cambió.
type FileChurn struct {
    Path          string
    Commits       int
    Insertions, Deletions int
    Authors       map[string]int
    LastTouched   time.Time
    ChurnScore    float64   // normalizado 0-100
}
```

### 3.3 Métricas

```go
// metrics.FileMetrics — resultado de analizar un archivo.
type FileMetrics struct {
    Path       string
    Lang       Language
    Total, Code, Comment, Blank int
    Complexity int          // estimación ciclomática
    MaxNesting int          // profundidad de anidamiento
    LongestFunc int         // líneas de la función más larga
}

// metrics.Complexity — heurística por lenguaje.
// Cuenta puntos de decisión: if/for/while/case/catch && || ? y anidamiento.
// No es McCabe exacto (eso exige un AST por lenguaje), es una aproximación
// comparable entre archivos del mismo lenguaje. Se documenta como tal.

// metrics.Hotspot — donde duele el repo.
type Hotspot struct {
    Path        string
    Churn       int      // veces modificado
    Complexity  int
    Authors     int
    Risk        float64  // churn_norm * 0.6 + complexity_norm * 0.4
    Reason      string    // explicación legible: "cambia seguido Y es complejo"
}
```

### 3.4 Dependencias

```go
// deps.Edge — una arista del grafo.
type Edge struct { From, To string; External bool }

// deps.Graph
type Graph struct {
    Nodes map[string]*Node   // paquetes/módulos internos
    Edges []Edge
    InternalDeps map[string][]string
    ExternalDeps map[string][]string  // por ecosistema: go.mod, package.json...
    Cycles [][]string                 // ciclos detectados → penaliza Architecture
    FanIn  map[string]int             // ¿quién depende de mí? (módulo núcleo)
    FanOut map[string]int             // ¿de quién dependo? (módulo frágil)
}
```

### 3.5 Salud

```go
// health.Dimension — una barra del reporte.
type Dimension struct {
    Key      string   // "Architecture"
    Score    float64  // 0-100
    Weight   float64  // peso en el composite
    Findings []Finding // evidencia: qué subió y qué bajó la nota
}

type Finding struct {
    Impact   int     // -30 .. +10
    Message  string  // "12 archivos superan 800 líneas"
    Evidence string  // "internal/report/html.go (1240)"
}

// health.Report
type Report struct {
    Score      float64      // composite ponderado
    Grade      string       // A+ .. F
    Dimensions []Dimension
}
```

### 3.6 Reporte

```go
// report.Analysis — raíz agregada, serializable a JSON.
type Analysis struct {
    Meta        Meta
    Languages   []LanguageStat
    LOC         LOCSummary
    Contributors []Author
    Churn       []FileChurn
    Hotspots    []Hotspot
    Complexity  ComplexitySummary
    Dependencies *Graph
    Todos       []TodoItem
    History     HistoryStats
    Health      Report
    Tree        *graph.Node   // para el mapa visual
}
```

---

## 4. Modelo de scoring

Cuatro dimensiones, pesos fijos. Cada una se calcula con señales medibles y produce
`Finding`s con evidencia — así el número se puede discutir.

| Dimensión | Peso | Señales |
|---|---|---|
| **Architecture** | 0.30 | ciclos en el grafo, profundidad de carpetas, archivos gigantes, fan-out máximo, dispersión de responsabilidades |
| **Testing** | 0.25 | ratio de archivos de test, ratio de LOC de test, tests por módulo, presencia de CI |
| **Documentation** | 0.20 | README (¿existe? ¿cuánto pesa?), ratio de comentarios, archivos `docs/`, docstrings por símbolo público |
| **Dependencies** | 0.25 | nº de deps externas vs tamaño del repo, deps sin fijar versión, lockfile presente, Ciclos externos |

Composite → `Grade`: `A+ ≥ 95`, `A ≥ 88`, `B ≥ 78`, `C ≥ 68`, `D ≥ 55`, si no `F`.

Salida objetivo:

```
Repository Health: 84/100  (B)

Architecture    █████████░ 91
Testing         ██████░░░░ 63
Documentation   ████████░░ 82
Dependencies    █████████░ 94
```

---

## 5. Flujo de ejecución

```
main
 └─ repo.Open(path)              → Repository (go-git)
     ├─ history.Extract()        → commits, autores, churn      [concurrente]
     ├─ languages.Classify()     → FileEntry[].Lang             [concurrente]
     ├─ metrics.AnalyzeFiles()   → LOC, complejidad             [concurrente, worker pool]
     ├─ deps.Build()             → grafo + ciclos
     ├─ todos.Scan()             → TODO/FIXME
     ├─ health.Evaluate(...)     → 4 dimensiones + composite
     └─ graph.Build()            → árbol con métricas por nodo
 └─ report.Render(analysis, format)
     ├─ terminal → barras ANSI a stdout
     ├─ json     → máquina-legible
     └─ html     → UI embebida con treemap + grafo + charts
```

---

## 6. Fases

| Fase | Contenido | Estado |
|---|---|---|
| 1 | Scaffold, `repo`, `history`, `languages` | ✅ |
| 2 | `metrics` (LOC, complejidad, hotspots) | ✅ |
| 3 | `deps`, `todos`, `graph` | ✅ |
| 4 | `health` + renderizadores terminal / JSON | ✅ |
| 5 | UI HTML: treemap, grafo de dependencias, timeline | ✅ |
| 6 | Pruebas sobre repo real + README + pulido | ✅ |

## 7. Decisiones que cambiaron durante la implementación

Tres cosas no salieron como estaban planeadas. Conviene dejarlas escritas:

1. **El historial no se lee con `go-git`.** `commit.Stats()` recalcula el diff de cada
   commit en Go: en un repo de 2 000 commits eso son decenas de segundos. Se cambió a
   una única pasada de `git log --numstat --no-renames`, que es el diff de C y tarda
   milisegundos. `go-git` sigue abriendo el repo y leyendo el árbol de HEAD.
2. **Los tests no penalizan Architecture.** Los ficheros de test de 3 000 líneas y los
   `.md` generados son reales, pero juzgarlos dos veces (en Architecture y en Testing)
   hundía la nota de cualquier proyecto bien testeado. Ahora solo cuenta el código de
   producción; el resto se evalúa en su propia dimensión.
3. **`?` no cuenta como bifurcación en TS/JS.** El encadenamiento opcional (`?.`) y las
   anotaciones de tipo (`?:`) aparecen constantemente y disparaban la complejidad de
   forma absurda. Fuera del catálogo de palabras de decisión salvo en Rust, donde `=>`
   sí es una rama de `match`.

## 8. Fase 2 (fuera del MVP)

- Comparativa entre dos commits/ramas (`gitscope diff main..feature`)
- Detección de código duplicado por fingerprint de tokens
- `--watch` para CI: falla el build si el health baja de un umbral
- Análisis de acoplamiento temporal (archivos que siempre cambian juntos)
