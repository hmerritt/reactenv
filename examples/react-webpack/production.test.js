import { JSDOM } from "jsdom";
import { expect, test } from "vitest";

test("the production bundle renders both reactenv placeholders", async () => {
	const dom = await JSDOM.fromFile("dist/index.html", {
		resources: "usable",
		runScripts: "dangerously",
	});
	try {
		const renderedValues = () => {
			const values = dom.window.document.querySelectorAll("#root strong");
			return Array.from(values, (element) => element.textContent);
		};
		await expect.poll(renderedValues).toEqual([
			"__reactenv.REACT_APP_VAR",
			"__reactenv.REACT_APP_API_URL",
		]);
	} finally {
		dom.window.close();
	}
});
