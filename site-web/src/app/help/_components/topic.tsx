/** One question under a part, at the address `#<id>`. */
export function Topic({
  id,
  children,
}: {
  id: string;
  children: React.ReactNode;
}) {
  return (
    <h3 id={id} className="mt-3 scroll-mt-6 font-semibold">
      {children}
    </h3>
  );
}
