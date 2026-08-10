import { createHashRouter } from "react-router-dom";

import App from "@/App";
import { ConnectionProfilesPage } from "@/pages/connection-profiles/ConnectionProfilesPage";
import { SchemaPage } from "@/pages/schema/SchemaPage";
import { WorkspacePage } from "@/pages/workspace/WorkspacePage";

export const router = createHashRouter([
  {
    path: "/",
    element: <App />,
    children: [
      {
        index: true,
        element: <ConnectionProfilesPage />,
      },
      { path: "schema", element: <SchemaPage /> },
      { path: "workspace", element: <WorkspacePage /> },
    ],
  },
]);
