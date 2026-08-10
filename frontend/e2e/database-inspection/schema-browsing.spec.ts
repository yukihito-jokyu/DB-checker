import type { ConnectionProfileData } from "../connection-profiles/connection-profiles.data";
import { ConnectionProfilesPage } from "../connection-profiles/connection-profiles.page";
import { expect, test } from "../fixtures/test";

function requiredEnvironment(name: string): string {
  const value = process.env[name];
  if (!value) {
    throw new Error(`${name} is required for database inspection E2E`);
  }

  return value;
}

function integrationMySQLProfile(): ConnectionProfileData {
  return {
    name: "E2E schema inspection",
    dbType: "mysql",
    host: requiredEnvironment("DB_CHECKER_E2E_MYSQL_HOST"),
    port: Number(requiredEnvironment("DB_CHECKER_E2E_MYSQL_PORT")),
    database: requiredEnvironment("DB_CHECKER_E2E_MYSQL_DATABASE"),
    user: requiredEnvironment("DB_CHECKER_E2E_MYSQL_USER"),
    password: requiredEnvironment("DB_CHECKER_E2E_MYSQL_PASSWORD"),
  };
}

test("利用者はテスト用 MySQL のスキーマとテーブル構造を閲覧できる", async ({
  page,
}) => {
  const profileData = integrationMySQLProfile();
  const connectionProfiles = new ConnectionProfilesPage(page);
  await connectionProfiles.open();

  const dialog = await connectionProfiles.openCreateDialog();
  await connectionProfiles.selectDatabaseType(dialog, profileData.dbType);
  await connectionProfiles.fillProfile(dialog, profileData);
  await connectionProfiles.save(dialog);

  const profile = connectionProfiles.profile(profileData.name);
  await expect(profile).toBeVisible();
  await profile.getByRole("button", { name: "この接続先を使用" }).click();
  await expect(profile.getByText("使用中")).toBeVisible();

  await page.getByRole("link", { name: "スキーマを閲覧" }).click();
  await expect(page.getByRole("heading", { name: "DB Checker" })).toBeVisible();
  await expect(page.getByText("候補 4件")).toBeVisible();

  await page.getByLabel("テーブル名を検索").fill("demo_customers");
  await expect(page.getByText("候補 1件")).toBeVisible();
  await page.getByText("demo_customers", { exact: true }).click();

  await expect(
    page.getByRole("heading", { name: "demo_customers" }),
  ).toBeVisible();
  await expect(page.getByRole("tab", { name: "構造" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  await expect(page.getByRole("rowheader", { name: "id" })).toBeVisible();
  await expect(page.getByRole("rowheader", { name: "email" })).toBeVisible();
});
