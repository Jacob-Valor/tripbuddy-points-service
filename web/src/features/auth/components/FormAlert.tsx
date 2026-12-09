export function FormAlert({ text }: { text: string | null }) {
  return (
    text && (
      <p role="alert" className="text-sm text-red">
        {text}
      </p>
    )
  );
}
