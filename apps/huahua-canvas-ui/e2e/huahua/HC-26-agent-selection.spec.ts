// HC-26：选中的节点被助手撤销（或被别人删掉）后，再和助手说话不能报「画布焦点节点已不存在」。环境见本目录 README.md。
import { expect, test } from "playwright/test";
import { canvasIdFromUrl, openCanvasContext, shot, waitEditor, waitServer } from "./helpers";

test("HC-26 选中的节点被撤销后，助手还能继续对话", async ({ browser }) => {
    const { context, page, errors } = await openCanvasContext(browser, { username: `hc26_${Date.now().toString(36)}`, password: "E2e-pass-2026", displayName: "花花测试员" });
    const rejected: string[] = [];
    page.on("response", async (res) => {
        if (res.status() === 400 && /\/agent\/runs/.test(res.url())) rejected.push(await res.text());
    });
    const panel = page.getByLabel("Agent 工作台");
    const input = page.getByLabel("Agent 输入");
    const say = async (text: string) => {
        await input.fill(text);
        await input.press("Enter");
        await expect(panel.getByText(text).first()).toBeVisible();
        await page.waitForTimeout(700);
        await expect(page.locator(".agent-panel-status")).toHaveText(/已完成/, { timeout: 40_000 });
    };
    await page.getByRole("button", { name: "新建画布" }).first().click();
    await waitEditor(page);
    const id = canvasIdFromUrl(page);
    await page.getByRole("button", { name: /^打开花花/ }).last().click();
    await input.waitFor();
    await page.getByRole("button", { name: /^执行权限/ }).last().click();
    await page.getByRole("menuitem", { name: "自动执行" }).click();
    await say("在画布上加一张便签，写「等下撤销」");
    const [node] = (await waitServer(page, id, (canvas) => canvas.nodes.length === 1)).nodes;

    await page.locator(`[data-node-id="${node.id}"]`).click({ position: { x: 20, y: 10 } });
    await expect(panel).toContainText("已选 1 个节点");
    await panel.getByRole("button", { name: /画布内容已保存/ }).last().click();
    await page.getByRole("button", { name: "撤销本次画布写入" }).last().click();
    await waitServer(page, id, (canvas) => canvas.nodes.length === 0);
    await expect(page.locator(`[data-node-id="${node.id}"]`)).toHaveCount(0);

    await expect(panel).not.toContainText("已选 1 个节点");

    await say("你好，介绍一下你自己");
    await expect(panel).toContainText("演练回复");
    await shot(page, "agent-after-undo");
    expect(rejected).toEqual([]);
    expect(errors).toEqual([]);
    await context.close();
});
