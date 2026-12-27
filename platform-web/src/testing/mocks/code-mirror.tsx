// The policy editor's code field as a textarea, for the tests of the
// screens around it: jsdom lays nothing out, so CodeMirror cannot be
// typed into there. `code-mirror.test.tsx` holds the real one.
export default function CodeMirror({
  value,
  onChange,
  invalid,
  describedBy,
  label,
  readOnly,
}: {
  value: string;
  onChange?: (text: string) => void;
  invalid: boolean;
  describedBy?: string;
  label: string;
  readOnly?: boolean;
}) {
  return (
    <textarea
      aria-label={label}
      aria-invalid={invalid || undefined}
      aria-describedby={describedBy}
      value={value}
      readOnly={readOnly}
      onChange={(event) => onChange?.(event.target.value)}
    />
  );
}
