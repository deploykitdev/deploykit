import { lexer, type MarkedToken, type Token } from "marked";
import type { ReactNode } from "react";
import { Code } from "./Code";
import { cx } from "./cx";
import { Link } from "./Link";
import { isWebLink } from "./webLink";

export function Markdown({ children, className }: { children: string; className?: string }) {
  return (
    <div className={cx("text-ui", className)}>
      <div className="flex max-w-prose flex-col gap-3">{blocks(lexer(children))}</div>
    </div>
  );
}

function blocks(tokens: Token[]): ReactNode[] {
  return tokens.map((token, i) => <Block key={i} token={token as MarkedToken} />);
}

function Block({ token }: { token: MarkedToken }) {
  switch (token.type) {
    case "space":
    case "def":
      return null;
    case "heading":
      return <h3 className="mt-3 text-sm font-semibold first:mt-0">{inline(token.tokens)}</h3>;
    case "paragraph":
      return <p>{inline(token.tokens)}</p>;
    case "list": {
      const List = token.ordered ? "ol" : "ul";
      return (
        <List start={token.ordered && token.start !== "" ? token.start : undefined} className={cx("flex flex-col gap-1.5 pl-4.5 marker:text-subtle", token.ordered ? "list-decimal" : "list-disc")}>
          {token.items.map((item, i) => (
            <li key={i} className="pl-0.5">
              {blocks(item.tokens)}
            </li>
          ))}
        </List>
      );
    }
    case "blockquote":
      return <blockquote className="flex flex-col gap-3 border-l-2 border-control pl-4 text-muted">{blocks(token.tokens)}</blockquote>;
    case "code":
      return <pre className="overflow-x-auto rounded-md border border-line bg-inset p-3 font-mono text-xs leading-5">{token.text}</pre>;
    case "hr":
      return <hr className="border-line" />;
    default:
      return <>{inline([token])}</>;
  }
}

function inline(tokens: Token[] = []): ReactNode[] {
  return tokens.map((token, i) => <Inline key={i} token={token as MarkedToken} />);
}

function Inline({ token }: { token: MarkedToken }) {
  switch (token.type) {
    case "text":
      return token.tokens ? <>{inline(token.tokens)}</> : <>{token.text}</>;
    case "escape":
      return <>{token.text}</>;
    case "strong":
      return <strong className="font-semibold">{inline(token.tokens)}</strong>;
    case "em":
      return <em>{inline(token.tokens)}</em>;
    case "del":
      return <del>{inline(token.tokens)}</del>;
    case "codespan":
      return <Code>{token.text}</Code>;
    case "br":
      return <br />;
    case "image":
      return <>{token.text}</>;
    case "link":
      return isWebLink(token.href) ? (
        <Link href={token.href} target="_blank" rel="noreferrer" className="underline">
          {inline(token.tokens)}
        </Link>
      ) : (
        <>{inline(token.tokens)}</>
      );
    default:
      return <>{token.raw}</>;
  }
}
