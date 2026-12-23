import { Card } from "../../components/Card";
import { FormSection } from "../../components/FormSection";
import { Radio, RadioGroup } from "../../components/RadioGroup";
import { t } from "../../lang";
import { setTheme, useTheme, type Theme } from "../../theme";
import { AccountPage } from "./AccountPage";

/**
 * It needs no API, since the choice is kept in this browser.
 */
export function Appearance() {
  const theme = useTheme();
  const themes: { value: Theme; label: string; hint?: string }[] = [
    { value: "system", label: t("System"), hint: t("Matches your device, and follows it when it switches.") },
    { value: "light", label: t("Light") },
    { value: "dark", label: t("Dark") },
  ];
  return (
    <AccountPage section="appearance" facts={[t("Saved in this browser")]}>
      <Card>
        <FormSection title={t("Theme")} description={t("Applies at once and is saved in this browser, the same choice as in the account menu.")}>
          <RadioGroup label={t("Theme")} value={theme} onValueChange={(v) => setTheme(v as Theme)}>
            {themes.map((choice) => (
              <Radio key={choice.value} value={choice.value} label={choice.label} hint={choice.hint} />
            ))}
          </RadioGroup>
        </FormSection>
      </Card>
    </AccountPage>
  );
}
