import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { ApiError, api } from "../api";
import { demoNodes } from "../mock";
import { NodeBatchNames } from "./NodeBatchNames";

it("saves only the selected draft names at the versions that were previewed", async () => {
  const nodes = demoNodes.slice(0, 3).map((node, index) => ({
    ...node, status: "published", id: String(index), name: "draft-" + index, config_version: 10 + index,
  }));
  const onSaved = vi.fn(async () => {});
  const patch = vi.spyOn(api, "patch").mockResolvedValueOnce({}).mockRejectedValueOnce(new ApiError(409, {code:"EDIT_VERSION_CONFLICT",message:"conflict"}));
  const post = vi.spyOn(api, "post");
  const view = render(<NodeBatchNames nodes={nodes} disabled={false} onSaved={onSaved} />);
  fireEvent.click(screen.getByRole("button", {name:"批量改名"}));
  fireEvent.click(screen.getByLabelText("选择 draft-0"));
  fireEvent.click(screen.getByLabelText("选择 draft-1"));
  fireEvent.change(screen.getByLabelText("名称前缀"), {target:{value:"SG "}});
  expect(screen.getByText("SG draft-1")).toBeTruthy();
  view.rerender(<NodeBatchNames nodes={nodes.map((node) => ({...node,config_version:40,name:"new"}))} disabled={false} onSaved={onSaved} />);
  fireEvent.click(screen.getByRole("button", {name:"保存 2 个草稿"}));
  await waitFor(() => expect(onSaved).toHaveBeenCalledOnce());
  expect(patch.mock.calls).toEqual([
    ["/nodes/0", {name:"SG draft-0"}, {configVersion:10}],
    ["/nodes/1", {name:"SG draft-1"}, {configVersion:11}],
  ]);
  expect(screen.getByText("草稿已保存")).toBeTruthy();
  expect(screen.getByText("版本已变化，请重新预览")).toBeTruthy();
  expect(post).not.toHaveBeenCalled();
});
