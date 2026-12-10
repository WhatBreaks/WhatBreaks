import React, { useEffect, useId, useState } from "react";
import { ChevronDown, Search } from "lucide-react";
import type { ResourceItem } from "../types";
import { parseProviderID, resourceKey } from "../utils/resource";

function componentLabel(resource: ResourceItem) {
  const { cluster, namespace, name } = parseProviderID(resource.provider_id);
  return [cluster, namespace, name].filter(Boolean).join("/");
}

interface ComponentPickerProps {
  resources: ResourceItem[];
  choice: string;
  invalid?: boolean;
  errorId?: string;
  onSelect: (choice: string) => void;
}

export function ComponentPicker({ resources, choice, invalid, errorId, onSelect }: ComponentPickerProps) {
  const inputId = useId();
  const listId = `${inputId}-options`;
  const [query, setQuery] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [activeIndex, setActiveIndex] = useState(-1);

  const search = query?.trim().toLowerCase() ?? "";
  const options = resources
    .filter((resource) => [resource.provider_id, resource.resource_type, resource.provider]
      .some((value) => value.toLowerCase().includes(search)))
    .map((resource) => ({
      value: resourceKey(resource),
      label: componentLabel(resource),
      metadata: `${resource.resource_type} · ${resource.provider}`,
    }));
  options.push({ value: "other", label: "Other...", metadata: "" });

  const selected = resources.find((resource) => resourceKey(resource) === choice);
  const selectedLabel = choice === "other" ? "Other..." : selected ? componentLabel(selected) : "";
  const activeId = open && options[activeIndex] ? `${listId}-${activeIndex}` : undefined;

  useEffect(() => {
    if (activeId) document.getElementById(activeId)?.scrollIntoView({ block: "nearest" });
  }, [activeId]);

  const close = () => {
    setOpen(false);
    setActiveIndex(-1);
  };

  const select = (value: string) => {
    onSelect(value);
    setQuery(null);
    close();
  };

  const handleKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    switch (event.key) {
      case "ArrowDown":
      case "ArrowUp": {
        event.preventDefault();
        const last = options.length - 1;
        setOpen(true);
        setActiveIndex(event.key === "ArrowDown"
          ? Math.min(activeIndex + 1, last)
          : activeIndex <= 0 ? last : activeIndex - 1);
        break;
      }
      case "Enter":
        if (open) {
          event.preventDefault();
          if (options[activeIndex]) select(options[activeIndex].value);
          else close();
        }
        break;
      case "Escape":
        if (open) {
          event.preventDefault();
          close();
        }
        break;
    }
  };

  return (
    <div className="form-field">
      <label htmlFor={inputId}>Component</label>
      <div className="resource-search-wrap">
        <Search size={13} className="resource-search-icon" aria-hidden="true" />
        <input
          id={inputId}
          className="resource-search-input"
          role="combobox"
          type="text"
          placeholder="Search components"
          aria-autocomplete="list"
          aria-expanded={open}
          aria-controls={open ? listId : undefined}
          aria-activedescendant={activeId}
          aria-invalid={invalid || undefined}
          aria-describedby={errorId}
          autoComplete="off"
          value={query ?? selectedLabel}
          onChange={(event) => {
            if (choice) onSelect("");
            setQuery(event.target.value);
            setOpen(true);
            setActiveIndex(-1);
          }}
          onFocus={() => setOpen(true)}
          onClick={() => setOpen(true)}
          onBlur={close}
          onKeyDown={handleKeyDown}
        />
        <ChevronDown size={13} className="resource-search-chevron" aria-hidden="true" />
        {open && (
          <div className="resource-dropdown" role="listbox" id={listId} aria-label="Components">
            {options.map(({ value, label, metadata }, index) => (
              <div
                key={value}
                id={`${listId}-${index}`}
                role="option"
                aria-selected={value === choice}
                className={`resource-dropdown-item${index === activeIndex ? " highlighted" : ""}`}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => select(value)}
              >
                <div className="resource-dropdown-item-id">{label}</div>
                {metadata && <div className="resource-dropdown-item-meta">{metadata}</div>}
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
