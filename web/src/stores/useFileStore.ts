import { defineStore } from 'pinia';
import { ref } from 'vue';
import type { FileContentResponse } from '../contract/schema';
import type { FileStoreContract } from '../contract/store';
import { extractErrorMessage, getStoreDependencies } from './registry';

export const useFileStore = defineStore('file', () => {
  const isOpen = ref<boolean>(false);
  const currentPath = ref<string | null>(null);
  const file = ref<FileContentResponse | null>(null);
  const loading = ref<boolean>(false);
  const error = ref<string | null>(null);

  async function openFile(path: string): Promise<void> {
    const { api } = getStoreDependencies();
    isOpen.value = true;
    currentPath.value = path;
    file.value = null;
    error.value = null;
    loading.value = true;
    try {
      const content = await api.readFile(path);
      if (isOpen.value && currentPath.value === path) {
        file.value = content;
      }
    } catch (err: unknown) {
      if (isOpen.value && currentPath.value === path) {
        error.value = extractErrorMessage(err, 'Failed to load file');
      }
    } finally {
      if (currentPath.value === path || !isOpen.value) {
        loading.value = false;
      }
    }
  }

  function close(): void {
    isOpen.value = false;
    currentPath.value = null;
    file.value = null;
    error.value = null;
    loading.value = false;
  }

  return {
    isOpen,
    currentPath,
    file,
    loading,
    error,
    openFile,
    close,
  };
});

export type FileStore = ReturnType<typeof useFileStore>;
type AssertFileStoreContract = FileStore extends FileStoreContract ? true : never;
export type _FileStoreContractCheck = AssertFileStoreContract;
