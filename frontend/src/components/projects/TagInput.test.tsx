import { fireEvent, render, screen, within } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { TagInput } from "./TagInput";

function Harness({
  initial = [],
  suggestions = ["HubTalk", "Binotel", "1С"],
  onSubmit = vi.fn(),
  maxTags,
  maxTagLength,
}: {
  initial?: string[];
  suggestions?: string[];
  onSubmit?: () => void;
  maxTags?: number;
  maxTagLength?: number;
}) {
  const [tags, setTags] = useState<string[]>(initial);
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit();
      }}
    >
      <TagInput
        id="tags-field"
        value={tags}
        onChange={setTags}
        suggestions={suggestions}
        maxTags={maxTags}
        maxTagLength={maxTagLength}
      />
    </form>
  );
}

describe("TagInput", () => {
  it("adds a free-form tag on Enter (trimmed) without submitting the form", () => {
    const onSubmit = vi.fn();
    render(<Harness onSubmit={onSubmit} />);

    const input = screen.getByLabelText("Ввод тегов");
    fireEvent.change(input, { target: { value: "  Новый тег  " } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(onSubmit).not.toHaveBeenCalled();
    const chips = screen.getAllByTestId("selected-tag");
    expect(chips).toHaveLength(1);
    expect(chips[0]).toHaveTextContent("Новый тег");
    expect(input).toHaveValue("");
  });

  it("adds tags on comma key and when pasting comma-separated values", () => {
    render(<Harness />);
    const input = screen.getByLabelText("Ввод тегов");

    // Comma keydown
    fireEvent.change(input, { target: { value: "Телефония" } });
    fireEvent.keyDown(input, { key: "," });
    expect(screen.getAllByTestId("selected-tag").map((el) => el.textContent)).toEqual([
      "Телефония×",
    ]);
    expect(input).toHaveValue("");

    // Comma inside value (e.g. mobile keyboard or paste)
    fireEvent.change(input, { target: { value: "  Битрикс ,  Аналитика , хвост" } });
    expect(screen.getAllByTestId("selected-tag").map((el) => el.textContent)).toEqual([
      "Телефония×",
      "Битрикс×",
      "Аналитика×",
    ]);
    expect(input).toHaveValue(" хвост");

    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getAllByTestId("selected-tag")).toHaveLength(4);
  });

  it("adds existing tags from quick suggestion chips by click and removes via ×", () => {
    render(<Harness suggestions={["HubTalk", "Binotel", "1С"]} />);

    const suggestionsBox = screen.getByTestId("tag-suggestions");
    const hubtalkBtn = within(suggestionsBox).getByRole("button", {
      name: "Добавить тег HubTalk",
    });
    fireEvent.click(hubtalkBtn);

    const chips = screen.getAllByTestId("selected-tag");
    expect(chips).toHaveLength(1);
    expect(chips[0]).toHaveTextContent("HubTalk");
    // Already selected tag is hidden from quick suggestions
    expect(
      within(screen.getByTestId("tag-suggestions")).queryByRole("button", {
        name: "Добавить тег HubTalk",
      }),
    ).not.toBeInTheDocument();

    // Remove via × button
    const removeBtn = within(chips[0]).getByRole("button", {
      name: "Удалить тег HubTalk",
    });
    expect(removeBtn).toHaveTextContent("×");
    fireEvent.click(removeBtn);

    expect(screen.queryAllByTestId("selected-tag")).toHaveLength(0);
    // Suggestion reappears once removed
    expect(
      within(screen.getByTestId("tag-suggestions")).getByRole("button", {
        name: "Добавить тег HubTalk",
      }),
    ).toBeInTheDocument();
  });

  it("ignores duplicates (exact and case-insensitive) and empty/whitespace strings", () => {
    render(<Harness initial={["Binotel"]} />);
    const input = screen.getByLabelText("Ввод тегов");

    // Empty and whitespace strings
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.change(input, { target: { value: "   " } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.change(input, { target: { value: "  ,  , " } });
    expect(screen.getAllByTestId("selected-tag")).toHaveLength(1);

    // Exact duplicate via Enter
    fireEvent.change(input, { target: { value: "Binotel" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.getAllByTestId("selected-tag")).toHaveLength(1);

    // Case-insensitive duplicate with spaces via comma
    fireEvent.change(input, { target: { value: "  binotel  " } });
    fireEvent.keyDown(input, { key: "," });
    expect(screen.getAllByTestId("selected-tag")).toHaveLength(1);

    // Duplicates inside a single pasted string
    fireEvent.change(input, { target: { value: "Новый, новый, НОВЫЙ," } });
    expect(screen.getAllByTestId("selected-tag")).toHaveLength(2);
    expect(screen.getAllByTestId("selected-tag")[1]).toHaveTextContent("Новый");
  });

  it("enforces maxTagLength and maxTags limits", () => {
    render(<Harness maxTags={2} maxTagLength={5} suggestions={[]} />);
    const input = screen.getByLabelText("Ввод тегов");

    fireEvent.change(input, { target: { value: "СлишкомДлинный" } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(screen.queryAllByTestId("selected-tag")).toHaveLength(0);
    expect(screen.getByRole("alert")).toHaveTextContent("Тег не длиннее 5 символов");

    fireEvent.change(input, { target: { value: "Один" } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.change(input, { target: { value: "Два" } });
    fireEvent.keyDown(input, { key: "Enter" });
    fireEvent.change(input, { target: { value: "Три" } });
    fireEvent.keyDown(input, { key: "Enter" });

    expect(screen.getAllByTestId("selected-tag")).toHaveLength(2);
    expect(screen.getByRole("alert")).toHaveTextContent("Максимум 2 тегов");
  });
});
