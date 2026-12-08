import {useCallback, useState} from 'react';

/** 对象菜单共用复制反馈；失败可见，不把拒绝访问当成复制成功。 */
export function useCopyText() {
  const [error, setError] = useState<string | null>(null);
  const copy = useCallback(async (text: string) => {
    setError(null);
    try {
      if (!navigator.clipboard) throw new Error('当前环境无法使用剪贴板');
      await navigator.clipboard.writeText(text);
    } catch {
      setError('无法复制，请检查剪贴板访问权限后重试。');
    }
  }, []);
  const clearError = useCallback(() => setError(null), []);
  return {copy, error, clearError};
}
