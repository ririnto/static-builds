declare module "markdownlint-cli2" {
  export function main(options: {
    logError: (message: string) => void;
    noGlobs: boolean;
    nonFileContents: Record<string, string>;
  }): Promise<number>;
}
