import { useCut } from "./store";
import type { CloudState } from "./types";

export type AccountBalance = {
  owner:string;
  balance:number | undefined;
  status:NonNullable<CloudState["balanceStatus"]>;
};

export function accountBalance(cloud:CloudState):AccountBalance {
  const owner=cloud.loggedIn ? cloud.user?.id || "" : "";
  const known=!!owner && typeof cloud.balance==="number" && Number.isFinite(cloud.balance) && cloud.balance>=0;
  const status=cloud.error?"offline":cloud.balanceStatus || (!cloud.loggedIn?"signedOut":known?"ready":"unknown");
  if(status==="ready" && known) return {owner,balance:cloud.balance,status};
  return {owner,balance:undefined,status:status==="ready"?"unknown":status};
}

export function useAccountBalance(): AccountBalance {
  return accountBalance(useCut(s=>s.cloud));
}

// Never reuse a pre-confirmation read after the wallet has changed.
export async function refreshAccountBalance():Promise<AccountBalance> {
  const prior=useCut.getState().cloud;
  await useCut.getState().loadCloud();
  const next=useCut.getState().cloud;
  // A newer in-flight request superseded this one. Fail closed until it lands.
  if(prior===next) return {owner:next.user?.id||"",status:"loading",balance:undefined};
  return accountBalance(next);
}
