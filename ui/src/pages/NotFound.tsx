import { Link } from "react-router";
import { useDocumentTitle } from "../components/documentTitle";

export function NotFound() {
  useDocumentTitle("Page not found");
  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-3">
      <h1 className="text-xl font-semibold">Page not found</h1>
      <Link to="/" className="text-sm text-zinc-600 underline hover:text-zinc-900">
        Go home
      </Link>
    </main>
  );
}
