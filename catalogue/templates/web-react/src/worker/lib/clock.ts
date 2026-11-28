export function now(env: { T12_NOW?: string }): Date {
  return env.T12_NOW ? new Date(env.T12_NOW) : new Date();
}
