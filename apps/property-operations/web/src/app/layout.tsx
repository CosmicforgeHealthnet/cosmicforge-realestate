import type { Metadata } from "next";
import "./style.css";

export const metadata: Metadata = {
  title: "Ownesto | Property Operations",
  description: "Manage your properties and company workspaces with Ownesto.",
  icons: { icon: "/brand/Icons/App-32.png", apple: "/brand/Icons/App-180.png" },
};

const initialiseAppearance = `try {
  const appearance = localStorage.getItem('ownesto:appearance');
  if (appearance === 'light' || appearance === 'dark') document.documentElement.dataset.theme = appearance;
  if (localStorage.getItem('ownesto:reduced-motion') === 'true') document.documentElement.dataset.motion = 'reduce';
} catch {}`;

export default function Layout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="en-NG" suppressHydrationWarning>
      <head>
        {/* eslint-disable-next-line @next/next/no-css-tags */}
        <link rel="stylesheet" href="/brand/Digital/ownesto.css" />
        <script dangerouslySetInnerHTML={{ __html: initialiseAppearance }} />
      </head>
      <body>
        {process.env.NODE_ENV === "development" && process.env.OWNESTO_REVIEW === "local" &&
          <aside style={{background:"#103F32",color:"#FAF7EE",padding:"8px 16px",textAlign:"center",fontSize:"0.875rem"}}>
            Local preview · Sample data only · Sign in with ada@example.test and code 123456
          </aside>}
        {children}
      </body>
    </html>
  );
}
