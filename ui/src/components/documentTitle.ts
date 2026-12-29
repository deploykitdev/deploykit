import { useEffect } from "react";

/**
 * useDocumentTitle names the browser tab, most specific first:
 * "Cloud providers · Settings · deploykit". Every page sets it, most
 * through PageHeader, so a tab never keeps the last page's name.
 */
export function useDocumentTitle(title: string | string[]) {
  const text = [title, "deploykit"].flat().filter(Boolean).join(" · ");
  useEffect(() => {
    document.title = text;
  }, [text]);
}
