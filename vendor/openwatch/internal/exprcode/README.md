# Structured expression assembly

Package `openwatch/internal/exprcode` assembles a bounded structured AST into detached expression bytecode. It preserves explicit native operation values, caller-supplied table slots/references, raw binary32 bits and ordered child occurrences. It has only standard-library dependencies.

The accepted subset and resource limits are encoded in the reviewed API and tests. Reference-mode authoring, opcode72 and other unsupported operations refuse with a zero candidate. Names are descriptive API labels, not recovered native/TED spellings. This is not all 73 opcode values or a text-language parser.

The caller must keep input/type data unchanged during assembly and owns the returned mutable candidate. `CallerScope` is opaque provenance; numeric instance bounds do not prove graph classes, ownership, native stores or writable references.

Graph storage, actual value/reference binding, complete graph validation, atomic staging/publication, preservation of replaced original programs and runtime execution remain separate integration gates. This package has no graph writer, evaluator, renderer, optimizer or publication API.
