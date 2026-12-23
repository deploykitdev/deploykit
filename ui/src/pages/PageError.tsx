import { Alert } from "../components/Alert";
import { Button } from "../components/Button";
import { useDocumentTitle } from "../components/documentTitle";
import { t } from "../lang";

export function PageError() {
  useDocumentTitle(t("Couldn't load the page"));
  return (
    <main className="mx-auto max-w-[400px] px-6 pt-[20vh]">
      <Alert
        status="error"
        title={t("Couldn't load the page")}
        action={
          <Button size="sm" onClick={() => location.reload()}>
            {t("Reload")}
          </Button>
        }
      >
        {t("deploykit may have been updated since you opened it. Reload to get the current version.")}
      </Alert>
    </main>
  );
}
