import { isApiError } from '../api/client';

interface ErrorSink {
  setErrors: (errors: Record<string, string>) => void;
}

/**
 * Puts server-side field errors (400 {"fields": {...}}) on the form and
 * returns a message for a form-level alert, or null if every error landed on
 * a field.
 */
export function applyServerErrors(form: ErrorSink, err: unknown, knownFields: string[]): string | null {
  if (!isApiError(err)) return 'Something went wrong. Please try again.';
  const onFields: Record<string, string> = {};
  const other: string[] = [];
  for (const [field, msg] of Object.entries(err.fields)) {
    if (knownFields.includes(field)) onFields[field] = capitalize(msg);
    else other.push(`${field} ${msg}`);
  }
  if (Object.keys(onFields).length > 0) form.setErrors(onFields);
  if (other.length > 0) return other.join('; ');
  if (Object.keys(onFields).length > 0) return null;
  return err.message;
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

export const EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
