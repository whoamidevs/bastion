// Wails cannot express Go's time.Time in TypeScript; the runtime sends RFC3339 strings.
// Declared as a class so generated models.ts can reference it both as a type and a value.
declare namespace time {
  class Time {
    constructor(source?: unknown);
  }
}
