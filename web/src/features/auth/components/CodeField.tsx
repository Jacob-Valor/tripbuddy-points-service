import { Input, Label } from "../../../components/ui/input";

// An authenticator code (6 digits, numeric keyboard, filled by the browser's one-time-code
// autofill) or, with recovery, one of the saved recovery codes. The browser refuses to submit a
// value that does not fit, so identity never spends one of its five tries on a typo.
export function CodeField({
  label,
  recovery,
  value,
  onChange,
}: {
  label: string;
  recovery: boolean;
  value: string;
  onChange: (v: string) => void;
}) {
  const digits = { inputMode: "numeric", pattern: "[0-9]{6}", maxLength: 6, autoComplete: "one-time-code" } as const;
  return (
    <Label>
      {label}
      <Input
        required
        autoFocus
        spellCheck={false}
        className="font-mono tracking-widest"
        value={value}
        onChange={(e) => onChange(recovery ? e.target.value : e.target.value.replace(/\D/g, ""))}
        {...(recovery ? { autoComplete: "off" } : digits)}
      />
    </Label>
  );
}
