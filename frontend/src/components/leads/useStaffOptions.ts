import { useEffect, useState } from "react";
import { listStaffUsers } from "@/lib/api";
import type { StaffUserDTO, UserProfile } from "@/types/crm";

export interface StaffOption {
  id: string;
  name: string;
}

/**
 * Active clinic employees who can be responsible for a lead (CRM-19).
 * Only clinic roles may list colleagues; topmd_support gets an empty list.
 */
export function useStaffOptions(user: UserProfile): StaffOption[] {
  const canList =
    user.role === "clinic_operator" || user.role === "clinic_admin";
  const [options, setOptions] = useState<StaffOption[]>([]);

  useEffect(() => {
    if (!canList) {
      setOptions([]);
      return;
    }
    let cancelled = false;
    listStaffUsers()
      .then((items: StaffUserDTO[]) => {
        if (cancelled) return;
        setOptions(
          items
            .filter(
              (u) =>
                u.is_active &&
                (u.role === "clinic_operator" || u.role === "clinic_admin"),
            )
            .map((u) => ({ id: u.id, name: u.full_name || u.email }))
            .sort((a, b) => a.name.localeCompare(b.name, "ru")),
        );
      })
      .catch(() => {
        // The selector simply stays empty; the lead itself still works.
        if (!cancelled) setOptions([]);
      });
    return () => {
      cancelled = true;
    };
  }, [canList, user.id]);

  return options;
}
