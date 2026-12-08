import {useCallback, useEffect, useRef, useState} from 'react';
import {z} from 'zod';
import {get} from '../api/http';

export const SERVICE_RECONNECTED = 'mpack:service-reconnected';
const readySchema = z.object({status: z.literal('ready'), db: z.literal(true)});

/** 本机服务是否就绪，与外部模组平台是否可达分开判断。恢复连接不导航页面。 */
export function useServiceConnection() {
  const [connection, setConnection] = useState<'checking' | 'online' | 'offline'>('checking');
  const current = useRef(connection);
  const mounted = useRef(false);
  const pending = useRef(false);
  const check = useCallback(async () => {
    if (pending.current) return;
    pending.current = true;
    try {
      await get('/api/readyz', readySchema);
      if (!mounted.current) return;
      const recovered = current.current === 'offline';
      current.current = 'online';
      setConnection('online');
      if (recovered) window.dispatchEvent(new Event(SERVICE_RECONNECTED));
    } catch {
      if (!mounted.current) return;
      current.current = 'offline';
      setConnection('offline');
    } finally {
      pending.current = false;
    }
  }, []);
  useEffect(() => {
    mounted.current = true;
    void check();
    const timer = window.setInterval(() => void check(), 5000);
    return () => { mounted.current = false; window.clearInterval(timer); };
  }, [check]);
  return {connection, retry: check};
}
