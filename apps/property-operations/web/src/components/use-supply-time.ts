import {useEffect,useState} from "react";

// Keep time-limited actions current on idle tabs. The gateway rechecks the exact expiry.
export function useSupplyTime(){
 const [now,update]=useState(()=>Date.now());
 useEffect(()=>{
  const tick=()=>update(Date.now());
  const timer=setInterval(tick,15000);
  document.addEventListener("visibilitychange",tick);
  return ()=>{clearInterval(timer);document.removeEventListener("visibilitychange",tick);};
 },[]);
 return now;
}
