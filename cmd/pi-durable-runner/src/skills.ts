import fs from "node:fs";
import path from "node:path";

export interface SkillMeta {
  name: string;
  description: string;
  filePath: string;
}

function parseFrontmatter(raw: string): { name?: string; description?: string } {
  if (!raw.startsWith("---")) {
    return {};
  }
  const end = raw.indexOf("\n---", 3);
  if (end < 0) {
    return {};
  }
  const block = raw.slice(3, end);
  const out: { name?: string; description?: string } = {};
  for (const line of block.split(/\r?\n/)) {
    const match = line.match(/^\s*([a-zA-Z0-9_-]+)\s*:\s*(.*)\s*$/);
    if (!match) continue;
    const key = match[1].toLowerCase();
    let val = match[2].trim();
    if ((val.startsWith('"') && val.endsWith('"')) || (val.startsWith("'") && val.endsWith("'"))) {
      val = val.slice(1, -1);
    }
    if (key === "name" && val) out.name = val;
    if (key === "description" && val) out.description = val;
  }
  return out;
}

export class SkillCatalog {
  private readonly skills = new Map<string, SkillMeta>();
  private readonly presetsDir?: string;

  constructor(dirs: string[], presetsDir?: string) {
    this.presetsDir = presetsDir?.trim() || undefined;
    for (const dir of dirs) {
      const trimmed = dir.trim();
      if (!trimmed || !fs.existsSync(trimmed)) {
        continue;
      }
      this.scanDir(trimmed);
    }
  }

  private scanDir(dir: string): void {
    let entries: fs.Dirent[];
    try {
      entries = fs.readdirSync(dir, { withFileTypes: true });
    } catch {
      return;
    }
    for (const entry of entries) {
      if (entry.isDirectory()) {
        const skillFile = path.join(dir, entry.name, "SKILL.md");
        if (fs.existsSync(skillFile)) {
          this.registerSkill(entry.name, skillFile);
        }
      } else if (entry.isFile() && entry.name.startsWith("skill-") && entry.name.endsWith(".md")) {
        const fallbackName = entry.name.slice("skill-".length, -".md".length);
        this.registerSkill(fallbackName, path.join(dir, entry.name));
      }
    }
  }

  private registerSkill(fallbackName: string, filePath: string): void {
    try {
      const raw = fs.readFileSync(filePath, "utf8");
      const fm = parseFrontmatter(raw);
      const name = fm.name || fallbackName;
      const description = fm.description || `Skill ${name}`;
      this.skills.set(name, { name, description, filePath });
    } catch {
      // ignore unreadable skill files
    }
  }

  list(): Array<{ name: string; description: string }> {
    return Array.from(this.skills.values())
      .map(({ name, description }) => ({ name, description }))
      .sort((a, b) => a.name.localeCompare(b.name));
  }

  read(name: string): string | undefined {
    const trimmed = name.trim();
    const meta = this.skills.get(trimmed);
    if (!meta) {
      return undefined;
    }
    return fs.readFileSync(meta.filePath, "utf8");
  }

  readPreset(name: string): string | undefined {
    if (!this.presetsDir) {
      return undefined;
    }
    const safe = name.trim().replace(/[^a-zA-Z0-9_-]/g, "");
    if (!safe) {
      return undefined;
    }
    const candidates = [
      path.join(this.presetsDir, `preset-${safe}.md`),
      path.join(this.presetsDir, `${safe}.md`),
    ];
    for (const filePath of candidates) {
      if (fs.existsSync(filePath)) {
        return fs.readFileSync(filePath, "utf8").trim();
      }
    }
    return undefined;
  }

  renderCatalogSummary(): string {
    const list = this.list();
    if (list.length === 0) {
      return "";
    }
    const lines = [
      "Available workflow skills (call `skill_read` with the skill `name` to load its full instructions before following it):",
    ];
    for (const item of list) {
      lines.push(`- \`${item.name}\`: ${item.description}`);
    }
    return lines.join("\n");
  }
}
