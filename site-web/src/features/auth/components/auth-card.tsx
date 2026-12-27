/** The card every way in and every way to an account is drawn on. */
export function AuthCard({ children }: { children: React.ReactNode }) {
  return (
    <div className="w-full max-w-sm rounded-xl border bg-card p-6 text-sm leading-5 text-card-foreground">
      {children}
    </div>
  );
}

/** The card's heading, one per step. */
export function AuthTitle({ children }: { children: React.ReactNode }) {
  return (
    <h1 className="text-[1.5rem] leading-8 font-semibold tracking-tight text-balance break-keep">
      {children}
    </h1>
  );
}
