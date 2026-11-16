#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <dirent.h>
#include <sys/stat.h>

void readDocumentFile(const char* filepath){
    FILE *fp = NULL;
    char buffer[1000];
    fp = fopen(filepath, "r");

    if(fp == NULL)
    {
        printf("cannot open file: %s\n", filepath);
        return;
    }

    printf("Reading file: %s\n", filepath);
    while (fgets(buffer, sizeof(buffer), fp) != NULL){
        size_t len = strlen(buffer);
        if (len > 0 && buffer[len-1]=='\n'){
            buffer[len-1] = '\0';
        }
        printf("%s\n", buffer);
    }
    fclose(fp);
}

void traverseFolder(const char* basePath)
{
    DIR *dir = opendir(basePath);
    if (dir == NULL)
    {
        printf("cannot open folder: %s\n", basePath);
        return;
    }

    struct dirent *entry;
    char fullPath[1024];
    struct stat statbuf;
    while ((entry = readdir(dir)) != NULL)
    {
        if (strcmp(entry->d_name, ".") == 0 || strcmp(entry->d_name, "..") == 0)
        {
            continue;
        }
        snprintf(fullPath, sizeof(fullPath), "%s/%s", basePath, entry->d_name);
        if (stat(fullPath, &statbuf) == 0 && S_ISDIR(statbuf.st_mode)){
            traverseFolder(fullPath);
        }
        else{
            readDocumentFile(fullPath);
        }
    }
    closedir(dir);
}
int main(void)
{
    traverseFolder("./20_newsgroups");
    return 0;
}