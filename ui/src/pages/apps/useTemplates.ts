import { useEffect, useState } from "react";
import { api, type TemplateSummary } from "../../api";

export function useTemplates(): TemplateSummary[] | undefined {
  const [templates, setTemplates] = useState<TemplateSummary[]>();
  useEffect(() => {
    let cancelled = false;
    api
      .catalog()
      .then((catalog) => !cancelled && setTemplates(catalog.templates))
      .catch(() => !cancelled && setTemplates([]));
    return () => {
      cancelled = true;
    };
  }, []);
  return templates;
}
