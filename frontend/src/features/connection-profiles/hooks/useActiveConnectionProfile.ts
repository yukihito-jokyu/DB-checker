import { useEffect, useState } from "react";

import { listConnectionProfiles } from "../services/connectionProfiles";
import type { ConnectionProfile } from "../types";

/** 使用中の接続プロファイルを取得する。 */
export function useActiveConnectionProfile() {
  const [activeProfile, setActiveProfile] = useState<ConnectionProfile>();

  useEffect(() => {
    void listConnectionProfiles()
      .then(({ activeProfileId, profiles }) =>
        setActiveProfile(
          profiles.find((profile) => profile.id === activeProfileId),
        ),
      )
      .catch(() => setActiveProfile(undefined));
  }, []);

  return activeProfile;
}
