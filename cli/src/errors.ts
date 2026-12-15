export const exitCodes = {
  error: 1,
  usage: 2,
  busy: 10,
  not_up: 11,
  needs_human: 12,
  wda_not_signed: 13,
  signature_expired: 14,
  not_configured: 17,
  lost: 18,
  version_mismatch: 19,
} as const;

/** An error for the user. The daemon's errors have the same form, with more codes. */
export interface Failure {
  code: string;
  exit: number;
  step?: string;
  message: string;
  fix?: string;
}

export class CliError extends Error {
  constructor(readonly failure: Failure) {
    super(failure.message);
  }
}

export function fail(code: keyof typeof exitCodes, message: string, fix?: string): CliError {
  return new CliError({ code, exit: exitCodes[code], message, fix });
}
